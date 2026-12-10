import {ExclusiveFetch, POST} from '../modules/fetch.ts';

const workspaceHeader = {'X-ColaFlow-Mail-Workspace': '1'};

export function initODMMailWorkspace() {
  const root = document.querySelector<HTMLElement>('#mail-workarea');
  const notice = root?.querySelector<HTMLElement>('#mail-workspace-status');
  if (!root || !notice) return;
  const area = root;
  const status = notice;
  const fetchWorkspace = new ExclusiveFetch();
  const workspacePath = window.location.pathname;
  let navigation = 0;

  function showLeadPicker(container: HTMLElement) {
    const picker = container.querySelector<HTMLDialogElement>('dialog[data-mail-lead-picker]');
    const close = picker?.querySelector<HTMLAnchorElement>('[data-mail-lead-close]');
    if (!picker || !close || typeof picker.showModal !== 'function') return;
    picker.removeAttribute('open');
    picker.showModal();
    picker.addEventListener('cancel', (event) => {
      event.preventDefault();
      window.location.assign(close.href);
    });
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

  async function navigate(url: URL, mode: 'click' | 'row' | 'history') {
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
      await fetchWorkspace.request(url.href, {headers: workspaceHeader, cache: 'no-store'})
        .onResponseError(() => announce('未能加载邮件。', url))
        .fetchText((body) => {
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
    const link = event.target.closest<HTMLAnchorElement>('a[data-mail-nav]');
    if (!link) return;
    const url = new URL(link.href);
    if (url.origin !== window.location.origin || url.pathname !== workspacePath) return;
    event.preventDefault();
    void navigate(url, link.hasAttribute('data-mail-row') ? 'row' : 'click');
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
    } else if (form.hasAttribute('data-mail-read')) {
      event.preventDefault();
      void markRead(form);
    }
  });
  window.addEventListener('popstate', () => {
    if (window.location.pathname === workspacePath) void navigate(new URL(window.location.href), 'history');
  });
}
