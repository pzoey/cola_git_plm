import {POST} from '../modules/fetch.ts';
import {registerGlobalInitFunc} from '../modules/observer.ts';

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
  if (!url || !generate || !apply || !points || !notice || !preview || !text || !body) return;
  generate.addEventListener('click', async () => {
    if (generate.disabled) return;
    const data = new FormData();
    const csrf = new FormData(form).get('_csrf');
    if (typeof csrf === 'string') data.set('_csrf', csrf);
    data.set('points', points.value);
    generate.disabled = true;
    preview.hidden = true;
    text.textContent = '';
    notice.textContent = '正在拟写回复…';
    const fallback = '未能拟写回复，你仍可手动编辑。';
    try {
      const response = await POST(url, {headers: {Accept: 'application/json'}, data, cache: 'no-store', redirect: 'error'});
      const result = await response.json() as {text?: string, truncated?: boolean, message?: string, errorMessage?: string};
      if (!response.ok || typeof result.text !== 'string' || !result.text.trim()) {
        notice.textContent = result.message || result.errorMessage || fallback;
        return;
      }
      text.textContent = result.text;
      notice.textContent = result.truncated ? '来信超长，草稿仅参考了前段，请核对。' : '请核对草稿；未保存，也未发送。';
      preview.hidden = false;
    } catch {
      notice.textContent = fallback;
    } finally {
      generate.disabled = false;
    }
  });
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
