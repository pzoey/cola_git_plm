import {POST} from '../modules/fetch.ts';
import {registerGlobalInitFunc} from '../modules/observer.ts';
import {getMailAIHistory, renderMailAIVersions} from './mail-ai-history.ts';

type ReplyResult = {text?: string, truncated?: boolean, message?: string, errorMessage?: string};

function bindMailReplyAI(form: HTMLFormElement) {
  const panel = form.querySelector<HTMLElement>('[data-mail-reply-ai]');
  const url = panel?.dataset.mailReplyAi;
  const generate = panel?.querySelector<HTMLButtonElement>('[data-mail-reply-generate]');
  const apply = panel?.querySelector<HTMLButtonElement>('[data-mail-reply-apply]');
  const points = panel?.querySelector<HTMLTextAreaElement>('#mail-reply-points');
  const notice = panel?.querySelector<HTMLElement>('[data-mail-reply-status]');
  const preview = panel?.querySelector<HTMLElement>('[data-mail-reply-preview]');
  const text = panel?.querySelector<HTMLElement>('[data-mail-reply-text]');
  const body = form.querySelector<HTMLTextAreaElement>('#mail-body');
  const version = panel?.querySelector<HTMLSelectElement>('[data-mail-reply-version]');
  if (!url || !generate || !apply || !points || !notice || !preview || !text || !body || !version) return;
  async function showReply(source: 'history' | 'generate', id = '') {
    if (!url || !generate || !points || !notice || !preview || !text || !version || generate.disabled) return;
    generate.disabled = version.disabled = true;
    notice.textContent = source === 'history' ? '正在读取历史草稿…' : '正在拟写回复…';
    const fallback = source === 'history' ? '历史草稿暂不可用。' : '未能拟写回复，你仍可手动编辑。';
    try {
      let result: ReplyResult | undefined;
      if (source === 'generate') {
        const data = new FormData();
        const csrf = new FormData(form).get('_csrf');
        if (typeof csrf === 'string') data.set('_csrf', csrf);
        data.set('points', points.value);
        const response = await POST(url, {headers: {Accept: 'application/json'}, data, cache: 'no-store', redirect: 'error'});
        result = await response.json() as ReplyResult;
        if (!response.ok || !result.text?.trim()) {
          notice.textContent = result.message || result.errorMessage || fallback;
          return;
        }
      }
      try {
        const history = await getMailAIHistory<ReplyResult>(url, {result_id: id});
        renderMailAIVersions(version, history.versions, history.selected_id);
        generate.textContent = history.versions.length ? '重新拟写' : '拟写回复';
        result = history.result ?? result;
      } catch {
        if (source === 'history') throw new Error(fallback);
      }
      if (!form.isConnected) return;
      if (!result?.text?.trim()) {
        preview.hidden = true;
        notice.textContent = '暂无已保存的拟写结果。';
        return;
      }
      text.textContent = result.text;
      notice.textContent = result.truncated
        ? '拟写结果已保留，仅参考来信前段；未写入正文，也未发送。'
        : '拟写结果已保留；未写入正文，也未发送。';
      preview.hidden = false;
    } catch {
      notice.textContent = fallback;
    } finally {
      generate.disabled = version.disabled = false;
    }
  }
  generate.addEventListener('click', () => void showReply('generate'));
  version.addEventListener('change', () => void showReply('history', version.value));
  void showReply('history');
  apply.addEventListener('click', () => {
    if (preview.hidden || !text.textContent) return;
    body.value = text.textContent + (body.value ? `\n\n${body.value.trimStart()}` : '');
    body.dispatchEvent(new Event('input', {bubbles: true}));
    body.focus();
    preview.hidden = true;
    notice.textContent = '已插入正文，发送前请核对。';
  });
}

export function initPersonalMail() {
  registerGlobalInitFunc('initPersonalMailSend', (form: HTMLFormElement) => {
    const send = form.querySelector<HTMLButtonElement>('[data-mail-send]');
    const save = form.querySelector<HTMLButtonElement>('[data-mail-save-draft]');
    if (!send) return;
    let submitted = false;
    form.addEventListener('submit', (event) => {
      if (submitted) {
        event.preventDefault();
        return;
      }
      submitted = true;
      const saving = save !== null && event.submitter === save;
      const button = saving ? save : send;
      if (!button) return;
      // Keep the submitter enabled for the browser to use its formaction.
      button.textContent = saving ? '保存中…' : '发送中…';
      button.setAttribute('aria-busy', 'true');
    });
    window.addEventListener('pageshow', () => {
      submitted = false;
      send.textContent = '发送邮件';
      send.removeAttribute('aria-busy');
      if (save) {
        save.textContent = '保存草稿';
        save.removeAttribute('aria-busy');
      }
    });
    bindMailReplyAI(form);
  });
}
