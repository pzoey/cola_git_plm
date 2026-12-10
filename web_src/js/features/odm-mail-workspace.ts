import {ExclusiveFetch, POST} from '../modules/fetch.ts';
import {getMailAIHistory, renderMailAIVersions} from './mail-ai-history.ts';
import type {MailAIHistory} from './mail-ai-history.ts';

const workspaceHeader = {'X-ColaFlow-Mail-Workspace': '1'};
type MailDemandItem = {requirement: string, evidence: string};
type MailDemandDraft = {requirements: MailDemandItem[], token: string, request?: string};
type MailDemandResult = {requirements?: MailDemandItem[], token?: string, truncated?: boolean, message?: string};
type MailReaderResult = {text?: string, truncated?: boolean, message?: string, errorMessage?: string};
type MailLeadSuggestion = {lead_id: string, lead_code: string, name: string, reason: string, evidence: string};
type MailLeadRecommendations = {
  suggestions?: MailLeadSuggestion[],
  candidate_count?: number,
  candidates_limited?: boolean,
  mail_text_truncated?: boolean,
  message?: string,
  errorMessage?: string,
};


export function initODMMailWorkspace() {
  const root = document.querySelector<HTMLElement>('#mail-workarea');
  const notice = root?.querySelector<HTMLElement>('#mail-workspace-status');
  if (!root || !notice) return;
  const area = root;
  const status = notice;
  const fetchWorkspace = new ExclusiveFetch();
  const workspacePath = window.location.pathname;
  let navigation = 0;
  const composeFetch = new ExclusiveFetch();
  const composeDialog = area.querySelector<HTMLDialogElement>('[data-mail-compose-dialog]');
  const aiDialog = area.querySelector<HTMLDialogElement>('[data-mail-ai-dialog]');
  const composePath = workspacePath.replace(/\/$/, '') + '/compose';
  let composeDirty = false;
  let composeSubmitting = false;
  const positionKey = 'colaflow-mail-workspace-position';

  function restorePosition() {
    try {
      const saved = JSON.parse(sessionStorage.getItem(positionKey) ?? 'null') as {url?: string, rows?: number, body?: number} | null;
      if (saved?.url !== window.location.href) return;
      area.querySelector('#mail-workspace-rows')?.scrollTo({top: saved.rows ?? 0});
      area.querySelector('.odm-mail-reader-scroll')?.scrollTo({top: saved.body ?? 0});
      sessionStorage.removeItem(positionKey);
    } catch { /* Position is optional when browser storage is unavailable. */ }
  }
  function rememberPosition() {
    try {
      sessionStorage.setItem(positionKey, JSON.stringify({
        url: window.location.href, rows: area.querySelector('#mail-workspace-rows')?.scrollTop ?? 0,
        body: area.querySelector('.odm-mail-reader-scroll')?.scrollTop ?? 0,
      }));
    } catch { /* Navigation still works without storage. */ }
  }
  function closeCompose() {
    if (composeSubmitting) return;
    if (composeDirty && !window.confirm('关闭后，未保存的修改会丢失。确定关闭？')) return;
    composeDialog?.close();
  }
  composeDialog?.addEventListener('input', () => { composeDirty = true; });
  composeDialog?.addEventListener('change', () => { composeDirty = true; });
  composeDialog?.addEventListener('submit', (event) => {
    if (event.defaultPrevented) return;
    composeSubmitting = true;
    rememberPosition();
  });
  composeDialog?.addEventListener('cancel', (event) => {
    event.preventDefault();
    closeCompose();
  });
  composeDialog?.addEventListener('close', () => {
    if (!composeDialog.open) composeDialog.replaceChildren();
  });
  restorePosition();

  async function openCompose(url: URL) {
    if (!composeDialog || composeDialog.open) return;
    const before = navigation;
    try {
      const response = composeFetch.request(url.href, {headers: workspaceHeader, cache: 'no-store'});
      response.onResponseError(() => window.location.assign(url.href));
      await response.fetchText((body) => {
        if (before !== navigation || composeDialog.open) return;
        const template = document.createElement('template');
        template.innerHTML = body;
        const panel = template.content.firstElementChild;
        if (!(panel instanceof HTMLElement) || !panel.hasAttribute('data-mail-compose-content')) {
          window.location.assign(url.href);
          return;
        }
        composeDirty = false;
        composeSubmitting = false;
        composeDialog.replaceChildren(panel);
        composeDialog.showModal();
        announce('');
      });
    } catch {
      if (before === navigation) window.location.assign(url.href);
    }
  }

  function openMailAI() {
    if (!aiDialog || aiDialog.open) return;
    const content = area.querySelector<HTMLTemplateElement>('template[data-mail-ai-template]');
    if (!content) return;
    // Move the active form back into the message's template on close, so
    // reopening it does not discard the preview or mount a second form.
    const header = document.createElement('header');
    header.className = 'odm-mail-head';
    const heading = document.createElement('h3');
    heading.id = 'mail-ai-heading';
    heading.textContent = 'AI 结果';
    const close = document.createElement('button');
    close.type = 'button';
    close.className = 'ui small basic button';
    close.textContent = '关闭';
    close.addEventListener('click', () => aiDialog.close());
    header.append(heading, close);
    aiDialog.replaceChildren(header, content.content);
    aiDialog.addEventListener('close', () => {
      if (aiDialog.open) return;
      for (const child of Array.from(aiDialog.childNodes).slice(1)) content.content.append(child);
      aiDialog.replaceChildren();
    }, {once: true});
    aiDialog.showModal();
    const form = aiDialog.querySelector<HTMLFormElement>('form[data-mail-ai-preview]');
    if (form) void previewMailReaderAI(form, 'history');
  }


  function showLeadPicker(container: HTMLElement) {
    const picker = container.querySelector<HTMLDialogElement>('dialog[data-mail-lead-picker]');
    const close = picker?.querySelector<HTMLAnchorElement>('[data-mail-lead-close]');
    if (!picker || !close || typeof picker.showModal !== 'function') return;
    picker.removeAttribute('open');
    picker.showModal();
    const demand = picker.querySelector<HTMLButtonElement>('[data-mail-demand-url]');
    const demandForm = demand?.closest<HTMLFormElement>('form[data-mail-capture]');
    if (demand && demandForm) void previewMailDemand(demand, demandForm, 'history');
    const recommend = picker.querySelector<HTMLButtonElement>('[data-mail-lead-recommend-url]');
    const recommendForm = recommend?.closest<HTMLFormElement>('form[data-mail-lead-recommend]');
    if (recommend && recommendForm) void previewMailLeadSuggestions(recommend, recommendForm, 'history');
    picker.addEventListener('cancel', (event) => {
      event.preventDefault();
      window.location.assign(close.href);
    });
  }

  function selectedMailExcerpt() {
    const selection = window.getSelection();
    if (!selection?.anchorNode || !selection.focusNode || selection.isCollapsed) return '';
    const text = area.querySelector<HTMLElement>('[data-mail-plain-text]');
    if (!text?.contains(selection.anchorNode) || !text.contains(selection.focusNode)) return '';
    return selection.toString().trim();
  }

  // Keep the explicitly selected text long enough to open the modal. Never
  // put it in the URL, browser history or storage.
  const excerpts = new WeakMap<HTMLAnchorElement, string>();
  area.addEventListener('pointerdown', (event) => {
    const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[data-mail-capture-open]') : null;
    if (link) excerpts.set(link, selectedMailExcerpt());
  });

  async function saveCapture(form: HTMLFormElement) {
    const error = form.querySelector<HTMLElement>('[data-mail-capture-error]');
    const submit = form.querySelector<HTMLButtonElement>('button[type="submit"]');
    if (!error || !submit || submit.disabled) return;
    error.hidden = true;
    const data = new FormData(form);
    submit.disabled = true;
    try {
      const resp = await POST(form.action, {
        headers: {...workspaceHeader, Accept: 'application/json'}, data, cache: 'no-store', redirect: 'error',
      });
      const result = await resp.json() as {message?: string, url?: string};
      if (resp.ok && result.url) {
        const url = new URL(result.url, window.location.href);
        if (url.origin === window.location.origin && url.pathname === workspacePath) {
          window.location.assign(url.href);
          return;
        }
      }
      error.textContent = result.message || '未能归入线索，请重试。';
    } catch {
      error.textContent = '未能归入线索，请重试。';
    } finally {
      submit.disabled = false;
    }
    error.hidden = false;
  }

  async function previewMailReaderAI(form: HTMLFormElement, source: 'history' | 'generate', id = '') {
    const kind = form.querySelector<HTMLSelectElement>('[data-mail-ai-kind]');
    const version = form.querySelector<HTMLSelectElement>('[data-mail-ai-version]');
    const generate = form.querySelector<HTMLButtonElement>('[data-mail-ai-generate]');
    const url = form.getAttribute('action');
    const notice = form.querySelector<HTMLElement>('[data-mail-ai-status]');
    const preview = form.querySelector<HTMLElement>('[data-mail-ai-result]');
    const title = form.querySelector<HTMLElement>('[data-mail-ai-title]');
    const text = form.querySelector<HTMLElement>('[data-mail-ai-text]');
    if (!url || !kind || !version || !generate || !notice || !preview || !title || !text || generate.disabled) return;
    const action = kind.value;
    if (action !== 'translate' && action !== 'summarize') return;
    const label = action === 'translate' ? '中文翻译' : '摘要';
    const fallback = source === 'history' ? '历史结果暂不可用。' : '生成失败，仍可阅读原文或查看旧版本。';
    generate.disabled = kind.disabled = version.disabled = true;
    notice.textContent = source === 'history' ? '正在读取历史结果…' : '正在生成…';
    if (source === 'history' && !id) {
      preview.hidden = true;
      version.hidden = true;
      generate.textContent = '生成';
    }
    try {
      let result: MailReaderResult | undefined;
      if (source === 'generate') {
        const data = new FormData(form);
        data.set('action', action);
        const resp = await POST(url, {headers: {Accept: 'application/json'}, data, cache: 'no-store', redirect: 'error'});
        result = await resp.json() as MailReaderResult;
        if (!resp.ok || !result.text?.trim()) {
          notice.textContent = result.message || result.errorMessage || fallback;
          return;
        }
      }
      try {
        const history = await getMailAIHistory<MailReaderResult>(url, {action, result_id: id});
        renderMailAIVersions(version, history.versions, history.selected_id);
        generate.textContent = history.versions.length ? '重新生成' : '生成';
        result = history.result ?? result;
      } catch {
        if (source === 'history') throw new Error(fallback);
      }
      if (!result?.text?.trim()) {
        preview.hidden = true;
        notice.textContent = `暂无已保存的${label}。`;
        return;
      }
      title.textContent = label;
      text.textContent = result.text;
      preview.hidden = false;
      notice.textContent = result.truncated ? '结果已保存；仅覆盖正文前段。' : '结果已保存，请以原文为准。';
    } catch {
      notice.textContent = fallback;
    } finally {
      generate.disabled = kind.disabled = version.disabled = false;
    }
  }

  async function previewMailLeadSuggestions(button: HTMLButtonElement, form: HTMLFormElement, source: 'history' | 'generate' = 'generate', id = '') {
    const notice = form.querySelector<HTMLElement>('[data-mail-lead-recommend-status]');
    const preview = form.querySelector<HTMLElement>('[data-mail-lead-recommend-result]');
    const choices = form.querySelector<HTMLElement>('[data-mail-lead-recommend-choices]');
    const submit = form.querySelector<HTMLButtonElement>('button[type="submit"]');
    const url = button.dataset.mailLeadRecommendUrl;
    const version = form.querySelector<HTMLSelectElement>('[data-mail-lead-version]');
    if (!url || !version || !notice || !preview || !choices || !submit || button.disabled) return;
    const data = new FormData();
    const fields = new FormData(form);
    for (const name of ['_csrf', 'lead_q']) {
      const value = fields.get(name);
      if (typeof value === 'string') data.set(name, value);
    }
    const fallback = '未能生成线索推荐，可以继续手动搜索。';
    button.disabled = version.disabled = true;
    preview.hidden = true;
    submit.disabled = true;
    choices.replaceChildren();
    notice.textContent = source === 'history' ? '正在读取推荐历史…' : '正在查找可关联线索…';
    try {
      let result: MailLeadRecommendations | undefined;
      if (source === 'generate') {
        const resp = await POST(url, {headers: {Accept: 'application/json'}, data, cache: 'no-store', redirect: 'error'});
        result = await resp.json() as MailLeadRecommendations;
        if (!resp.ok || !Array.isArray(result.suggestions)) {
          notice.textContent = result.message || result.errorMessage || fallback;
          return;
        }
      }
      if (result?.candidate_count !== 0) {
        try {
          const history = await getMailAIHistory<MailLeadRecommendations>(url, {lead_q: String(data.get('lead_q') ?? ''), result_id: id});
          renderMailAIVersions(version, history.versions, history.selected_id);
          button.textContent = history.versions.length ? '重新推荐' : '推荐线索';
          result = history.result ?? result;
        } catch {
          if (source === 'history') throw new Error('历史推荐暂不可用');
        }
      }
      if (!form.isConnected) return;
      if (!result || !Array.isArray(result.suggestions)) {
        notice.textContent = '暂无已保存的推荐。';
        return;
      }
      if (result.candidate_count === 0) {
        notice.textContent = '当前搜索范围没有可关联的候选线索，未调用 AI。';
        return;
      }
      const limits = [
        result.candidates_limited ? `仅比较了最近更新的 ${result.candidate_count} 条候选，可通过搜索缩小范围。` : '',
        result.mail_text_truncated ? '邮件超长，仅参考了前段。' : '',
      ].filter(Boolean).join(' ');
      if (!result.suggestions.length) {
        notice.textContent = ['没有找到依据充分的推荐，可继续手动关联。', limits].filter(Boolean).join(' ');
        return;
      }
      for (const item of result.suggestions) {
        const input = document.createElement('input');
        input.type = 'checkbox';
        input.name = 'lead_ids';
        input.value = item.lead_id;
        const label = document.createElement('label');
        label.className = 'checkbox-label';
        label.append(input, document.createTextNode(`${item.lead_code} ${item.name}`));
        const reason = document.createElement('p');
        reason.className = 'help';
        reason.textContent = `理由：${item.reason}`;
        const evidence = document.createElement('p');
        evidence.className = 'help';
        evidence.textContent = `邮件依据：${item.evidence}`;
        const row = document.createElement('div');
        row.append(label, reason, evidence);
        choices.append(row);
      }
      preview.hidden = false;
      notice.textContent = ['请核对原文并勾选，确认后才会关联。', limits].filter(Boolean).join(' ');
    } catch {
      if (form.isConnected) notice.textContent = fallback;
    } finally {
      button.disabled = version.disabled = false;
    }
  }

  const demandDrafts = new WeakMap<HTMLFormElement, MailDemandDraft>();

  async function previewMailDemand(button: HTMLButtonElement, form: HTMLFormElement, source: 'history' | 'generate' = 'generate', id = '') {
    const status = form.querySelector<HTMLElement>('[data-mail-demand-status]');
    const preview = form.querySelector<HTMLElement>('[data-mail-demand-preview]');
    const list = form.querySelector<HTMLOListElement>('[data-mail-demand-items]');
    const apply = form.querySelector<HTMLButtonElement>('button[data-mail-demand-apply]');
    const version = form.querySelector<HTMLSelectElement>('[data-mail-demand-version]');
    const url = button.dataset.mailDemandUrl;
    if (!status || !preview || !list || !apply || !version || !url || button.disabled) return;
    button.disabled = version.disabled = true;
    status.hidden = false;
    status.textContent = source === 'history' ? '正在读取需求历史…' : '正在提取需求…';
    preview.hidden = true;
    demandDrafts.delete(form);
    list.replaceChildren();
    try {
      let result: MailDemandResult | undefined;
      let history: MailAIHistory<MailDemandResult> | undefined;
      if (source === 'generate') {
        const data = new FormData();
        const fields = new FormData(form);
        for (const name of ['_csrf', 'request_token']) {
          const value = fields.get(name);
          if (typeof value === 'string') data.set(name, value);
        }
        const resp = await POST(url, {headers: {Accept: 'application/json'}, data, cache: 'no-store', redirect: 'error'});
        result = await resp.json() as MailDemandResult;
        if (!resp.ok || !Array.isArray(result.requirements)) {
          status.textContent = result.message || '未能提取需求，可继续手工填写。';
          return;
        }
      }
      try {
        history = await getMailAIHistory<MailDemandResult>(url, {result_id: id});
        renderMailAIVersions(version, history.versions, history.selected_id);
        button.textContent = history.versions.length ? '重新提取' : '提取需求';
        result = history.result ?? result;
      } catch {
        if (source === 'history') throw new Error('需求历史暂不可用');
      }
      if (!form.isConnected) return;
      if (!result || !Array.isArray(result.requirements)) {
        status.textContent = '暂无已保存的提取结果。';
        return;
      }
      const limit = result.truncated ? '（仅分析了正文前段）' : '';
      if (!result.requirements.length) {
        status.textContent = `此次未提取到明确的客户需求${limit}。`;
        return;
      }
      const original = area.querySelector('[data-mail-plain-text]')?.textContent?.replaceAll('\r\n', '\n') ?? '';
      for (const row of result.requirements) {
        const item = document.createElement('li');
        const title = document.createElement('label');
        const pick = document.createElement('input');
        pick.type = 'checkbox';
        pick.checked = true;
        pick.disabled = !result.token;
        pick.dataset.mailDemandPick = '';
        const titleText = document.createElement('strong');
        titleText.textContent = row.requirement;
        title.append(pick, titleText);
        const evidence = document.createElement('details');
        const caption = document.createElement('summary');
        caption.textContent = '定位原文依据';
        const context = document.createElement('p');
        context.dataset.mailEvidenceContext = '';
        const offset = original.indexOf(row.evidence);
        if (offset >= 0 && row.evidence) {
          const end = offset + row.evidence.length;
          const mark = document.createElement('mark');
          mark.textContent = row.evidence;
          context.append(original.slice(Math.max(0, offset - 90), offset), mark, original.slice(end, end + 90));
        } else {
          context.textContent = row.evidence;
        }
        evidence.append(caption, context);
        item.append(title, evidence);
        list.append(item);
      }
      if (result.token) {
        demandDrafts.set(form, {requirements: result.requirements, token: result.token, request: history?.request_token});
      }
      status.textContent = history?.confirmed
        ? '这版已归入线索，仍可查看原文和提取结果。'
        : `已保存 ${result.requirements.length} 条需求${limit}。核对后勾选需要归入的内容。`;
      preview.hidden = false;
      apply.disabled = !result.token;
    } catch {
      status.textContent = source === 'history' ? '历史需求暂不可用，可继续手工填写。' : '未能提取需求，可继续手工填写。';
    } finally {
      button.disabled = version.disabled = false;
    }
  }

  function applyMailDemand(button: HTMLButtonElement, form: HTMLFormElement) {
    const draft = demandDrafts.get(form);
    const field = form.querySelector<HTMLTextAreaElement>('#mail-capture-content');
    const kind = form.querySelector<HTMLSelectElement>('#mail-capture-kind');
    const option = kind?.querySelector<HTMLOptionElement>('option[value="ai_extract"]');
    const token = form.querySelector<HTMLInputElement>('input[name="ai_preview_token"]');
    const status = form.querySelector<HTMLElement>('[data-mail-demand-status]');
    if (!draft || !field || !kind || !option || !token || !status) return;
    const request = form.querySelector<HTMLInputElement>('input[name="request_token"]');
    if (kind.value === 'ai_extract' && token.value && field.value.trim()) {
      status.textContent = '已使用一版 AI 内容。如需换版本，请先清空跟进文字。';
      return;
    }
    const picks = [...form.querySelectorAll<HTMLInputElement>('[data-mail-demand-pick]')];
    const bullets = draft.requirements.filter((_, index) => picks[index]?.checked).map((item) => `• ${item.requirement}`).join('\n');
    if (!bullets) {
      status.textContent = '请勾选要归入的需求。';
      return;
    }
    const existing = field.value.trimEnd();
    const combined = existing ? `${existing}\n\n${bullets}` : bullets;
    if (field.maxLength >= 0 && combined.length > field.maxLength) {
      status.textContent = '追加后会超过文字上限，请先精简跟进文字。';
      return;
    }
    field.value = combined;
    option.hidden = false;
    option.disabled = false;
    kind.value = 'ai_extract';
    token.value = draft.token;
    if (request && draft.request) request.value = draft.request;
    button.disabled = true;
    status.textContent = '已追加到跟进文字。你可先修改，点击「确认归入线索」才会保存。';
  }

  showLeadPicker(area);

  const announce = (text: string, url?: URL) => {
    status.textContent = text;
    status.hidden = !text;
    if (url) {
      const link = document.createElement('a');
      link.href = url.href;
      link.textContent = '整页打开';
      status.append(' ', link);
    }
  };

  async function markRead(form: HTMLFormElement) {
    const field = form.querySelector<HTMLInputElement>('input[name="read"]');
    const button = form.querySelector<HTMLButtonElement>('button[type="submit"]');
    if (!field || !button || button.disabled) return;
    const id = form.dataset.mailRead ?? '';
    const read = field.value === 'true';
    const requestVersion = navigation;
    const current = () => form.isConnected && requestVersion === navigation;
    button.disabled = true;
    try {
      const res = await POST(form.action, {headers: workspaceHeader, data: new FormData(form), cache: 'no-store', redirect: 'error'});
      if (res.status !== 204) throw new Error('读取状态未保存');
      if (!current()) return;
      field.value = String(!read);
      button.textContent = read ? '标记未读' : '标记已读';
      const readerBadge = area.querySelector<HTMLElement>('[data-mail-reader-unread]');
      if (readerBadge) readerBadge.hidden = read;
      const row = area.querySelector<HTMLElement>(`[data-mail-row="${CSS.escape(id)}"]`);
      row?.classList.toggle('odm-mail-unread', !read);
      row?.querySelector('[data-mail-unread-label]')?.remove();
      if (!read) {
        const badge = document.createElement('span');
        badge.setAttribute('data-mail-unread-label', '');
        badge.textContent = '未读';
        row?.querySelector('.odm-mail-row-badges')?.append(badge);
      }
    } catch {
      if (current()) announce('未能保存阅读状态，可以重试。');
    } finally {
      button.disabled = false;
    }
  }

  async function navigate(url: URL, mode: 'click' | 'row' | 'history', excerpt = '') {
    const old = area.querySelector<HTMLElement>('#mail-workspace');
    if (!old) return;
    const version = ++navigation;
    const scrollTop = old.querySelector('#mail-workspace-rows')?.scrollTop ?? 0;
    const oldURL = new URL(old.dataset.mailUrl ?? window.location.href, window.location.href);
    const keepRowsPosition = oldURL.searchParams.get('account_id') === url.searchParams.get('account_id')
      && oldURL.searchParams.get('folder') === url.searchParams.get('folder')
      && oldURL.searchParams.get('q') === url.searchParams.get('q')
      && oldURL.searchParams.get('unread') === url.searchParams.get('unread')
      && oldURL.searchParams.get('page') === url.searchParams.get('page');
    old.setAttribute('aria-busy', 'true');
    announce('正在加载…');
    try {
      const response = fetchWorkspace.request(url.href, {headers: workspaceHeader, cache: 'no-store'});
      response.onResponseError(() => announce('未能加载邮件。', url));
      await response.fetchText((body) => {
        const template = document.createElement('template');
        template.innerHTML = body;
        const next = template.content.firstElementChild;
        if (!(next instanceof HTMLElement) || next.id !== 'mail-workspace' || !next.dataset.mailUrl) {
          // Sign-in redirects and non-workspace responses are handled by normal navigation.
          window.location.assign(url.href);
          return;
        }
        const target = new URL(next.dataset.mailUrl, window.location.href);
        if (target.origin !== window.location.origin || target.pathname !== workspacePath) {
          announce('邮件地址无效。', url);
          return;
        }
        old.replaceWith(next);
        const compose = area.querySelector<HTMLAnchorElement>('.odm-mail-page-head a[data-mail-compose]');
        if (compose && next.dataset.mailComposeUrl) compose.href = next.dataset.mailComposeUrl;
        if (mode === 'history') {
          if (target.href !== window.location.href) history.replaceState(null, '', target);
        } else if (target.href !== window.location.href) {
          history.pushState(null, '', target);
        }
        if (keepRowsPosition) {
          next.querySelector('#mail-workspace-rows')?.scrollTo({top: scrollTop});
        }
        announce('');
        if (mode === 'row') {
          next.querySelector<HTMLElement>('#mail-reader-heading')?.focus({preventScroll: true});
          const form = next.querySelector<HTMLFormElement>('form[data-mail-read]');
          if (form?.querySelector<HTMLInputElement>('input[name="read"]')?.value === 'true') void markRead(form);
        } else if (mode === 'click') {
          next.querySelector<HTMLElement>('#mail-list-heading')?.focus({preventScroll: true});
        }
        if (excerpt) {
          const field = next.querySelector<HTMLTextAreaElement>('#mail-capture-content');
          const kind = next.querySelector<HTMLSelectElement>('#mail-capture-kind');
          if (field && kind) {
            field.value = excerpt.length <= field.maxLength ? excerpt : excerpt.slice(0, field.maxLength);
            kind.value = 'excerpt';
          }
        }
        showLeadPicker(next);
      });
    } catch {
      if (version === navigation) announce('未能加载邮件，请重试。', url);
    } finally {
      if (version === navigation) old.removeAttribute('aria-busy');
    }
  }

  area.addEventListener('click', (event) => {
    if (!(event.target instanceof Element) || event.defaultPrevented || event.button !== 0
        || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    if (event.target.closest('[data-mail-compose-close]') && composeDialog?.contains(event.target)) {
      event.preventDefault();
      closeCompose();
      return;
    }
    const compose = event.target.closest<HTMLAnchorElement>('a[data-mail-compose]');
    if (compose && composeDialog && typeof composeDialog.showModal === 'function') {
      const url = new URL(compose.href);
      if (url.origin === window.location.origin && url.pathname === composePath) {
        event.preventDefault();
        rememberPosition();
        void openCompose(url);
        return;
      }
    }
    if (event.target.closest('[data-mail-ai-open]')) {
      openMailAI();
      return;
    }
    const recommendButton = event.target.closest<HTMLButtonElement>('button[data-mail-lead-recommend-url]');
    const recommendForm = recommendButton?.closest<HTMLFormElement>('form[data-mail-lead-recommend]');
    if (recommendButton && recommendForm) {
      void previewMailLeadSuggestions(recommendButton, recommendForm);
      return;
    }
    const demandButton = event.target.closest<HTMLButtonElement>('button[data-mail-demand-url], button[data-mail-demand-apply]');
    const captureForm = demandButton?.closest<HTMLFormElement>('form[data-mail-capture]');
    if (demandButton && captureForm) {
      if (demandButton.hasAttribute('data-mail-demand-url')) void previewMailDemand(demandButton, captureForm);
      else applyMailDemand(demandButton, captureForm);
      return;
    }
    const link = event.target.closest<HTMLAnchorElement>('a[data-mail-nav]');
    if (!link) return;
    const url = new URL(link.href);
    if (link.hasAttribute('data-mail-ai-capture')) aiDialog?.close();
    if (url.origin !== window.location.origin || url.pathname !== workspacePath) return;
    event.preventDefault();
    const excerpt = link.hasAttribute('data-mail-capture-open') ? (excerpts.get(link) ?? selectedMailExcerpt()) : '';
    excerpts.delete(link);
    void navigate(url, link.hasAttribute('data-mail-row') ? 'row' : 'click', excerpt);
  });

  area.addEventListener('change', (event) => {
    const input = event.target;
    if (input instanceof HTMLSelectElement) {
      const reader = input.closest<HTMLFormElement>('form[data-mail-ai-preview]');
      if (reader) {
        void previewMailReaderAI(reader, 'history', input.hasAttribute('data-mail-ai-version') ? input.value : '');
        return;
      }
      if (input.hasAttribute('data-mail-demand-version')) {
        const form = input.closest<HTMLFormElement>('form[data-mail-capture]');
        const button = form?.querySelector<HTMLButtonElement>('[data-mail-demand-url]');
        if (form && button) void previewMailDemand(button, form, 'history', input.value);
        return;
      }
      if (input.hasAttribute('data-mail-lead-version')) {
        const form = input.closest<HTMLFormElement>('form[data-mail-lead-recommend]');
        const button = form?.querySelector<HTMLButtonElement>('[data-mail-lead-recommend-url]');
        if (form && button) void previewMailLeadSuggestions(button, form, 'history', input.value);
        return;
      }
    }
    if (!(input instanceof HTMLInputElement) || input.name !== 'lead_ids') return;
    const form = input.closest<HTMLFormElement>('form[data-mail-lead-recommend]');
    const submit = form?.querySelector<HTMLButtonElement>('button[type="submit"]');
    if (form && submit) submit.disabled = !form.querySelector('input[name="lead_ids"]:checked');
  });

  area.addEventListener('submit', (event) => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    if (form.hasAttribute('data-mail-search')) {
      const url = new URL(form.action);
      for (const [field, value] of new FormData(form)) {
        if (typeof value === 'string' && value) url.searchParams.set(field, value);
      }
      event.preventDefault();
      void navigate(url, 'click');
    } else if (form.hasAttribute('data-mail-capture')) {
      event.preventDefault();
      void saveCapture(form);
    } else if (form.hasAttribute('data-mail-ai-preview')) {
      event.preventDefault();
      void previewMailReaderAI(form, 'generate');
    } else if (form.hasAttribute('data-mail-read')) {
      event.preventDefault();
      void markRead(form);
    }
  });
  window.addEventListener('popstate', () => {
    if (window.location.pathname === workspacePath) void navigate(new URL(window.location.href), 'history');
  });
}
