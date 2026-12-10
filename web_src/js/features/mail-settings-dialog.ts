import {GET, POST} from '../modules/fetch.ts';

const headers = {'X-ColaFlow-Mail-Workspace': '1'};

export function revealInvalidMailSetting(event: Event) {
  if (!(event.target instanceof Element)) return;
  const details = event.target.closest<HTMLDetailsElement>('details.odm-mail-settings-protocol');
  if (details) details.open = true;
}

export function initMailSettingsDialog(
  area: HTMLElement, workspacePath: string, {refresh, keepPosition}: {refresh: () => void, keepPosition: () => void},
) {
  const dialog = area.querySelector<HTMLDialogElement>('[data-mail-settings-dialog]');
  if (!dialog || typeof dialog.showModal !== 'function') return;
  const modal = dialog;
  const listPath = workspacePath.replace(/\/$/, '') + '/accounts';
  let busy = false;
  let dirty = false;
  let changed = false;
  let trigger: HTMLAnchorElement | undefined;

  function error(message: string) {
    const node = modal.querySelector<HTMLElement>('[data-mail-settings-error]');
    if (!node) return;
    node.textContent = message;
    node.hidden = false;
    node.scrollIntoView({block: 'nearest'});
  }

  function canDiscard() {
    return !dirty || window.confirm('未保存的邮箱设置会丢失，确定离开吗？');
  }

  function close() {
    if (!busy && canDiscard()) modal.close();
  }

  function setBusy(value: boolean) {
    busy = value;
    if (value) modal.setAttribute('aria-busy', 'true');
    else modal.removeAttribute('aria-busy');
    const panel = modal.querySelector<HTMLElement>('[data-mail-settings-panel]');
    if (panel) panel.inert = value;
  }

  async function render(response: Response) {
    if (response.redirected || (!response.ok && response.status !== 400)) return false;
    const template = document.createElement('template');
    template.innerHTML = await response.text();
    const next = template.content.firstElementChild;
    if (!(next instanceof HTMLElement) || !next.hasAttribute('data-mail-settings-panel')) return false;
    changed ||= next.hasAttribute('data-mail-settings-saved');
    dirty = false;
    modal.replaceChildren(next);
    if (!modal.open) modal.showModal();
    modal.scrollTop = 0;
    next.querySelector<HTMLElement>('#mail-settings-heading')?.focus({preventScroll: true});
    return true;
  }

  async function open(url: URL, opener?: HTMLAnchorElement) {
    const wasOpen = modal.open;
    setBusy(true);
    if (opener) trigger = opener;
    try {
      const response = await GET(url.href, {headers, cache: 'no-store'});
      if (opener && !opener.isConnected) return;
      if (await render(response)) return;
    } catch { /* A failed read can use the normal settings page. */ } finally {
      setBusy(false);
    }
    if (opener && !opener.isConnected) return;
    if (wasOpen) error('未能加载邮箱配置，请重试。');
    else {
      keepPosition();
      window.location.assign(url.href);
    }
  }

  async function submit(form: HTMLFormElement, isTest: boolean) {
    const url = new URL(form.getAttribute('action') ?? '', window.location.href);
    if (url.origin !== window.location.origin || (!isTest && url.pathname !== listPath)
        || (isTest && (!url.pathname.startsWith(listPath) || !/^\/\d+\/test$/.test(url.pathname.slice(listPath.length))))) return;
    const data = new URLSearchParams();
    for (const [key, value] of new FormData(form)) {
      if (typeof value === 'string') data.append(key, value);
    }
    setBusy(true);
    try {
      const response = await POST(url.href, {headers, data, cache: 'no-store'});
      if (await render(response)) return;
    } catch { /* Do not automatically repeat a write on connection failure. */ } finally {
      setBusy(false);
    }
    if (!isTest) changed = true;
    error(isTest ? '未能取得连接测试结果，请重试。' : '未能确认保存结果，请关闭后重新查看邮箱列表，不要重复提交。');
    if (!isTest) {
      const button = modal.querySelector<HTMLButtonElement>('button[form="mail-account-edit"]');
      if (button) button.disabled = true;
    }
  }

  area.addEventListener('click', (event) => {
    if (!(event.target instanceof Element) || event.defaultPrevented || event.button !== 0
        || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const target = event.target;
    if (modal.contains(target) && target.closest('[data-mail-settings-close]')) {
      close();
      return;
    }
    const link = target.closest<HTMLAnchorElement>('a[data-mail-settings-open], a[data-mail-settings-nav]');
    if (!link) return;
    const opener = link.hasAttribute('data-mail-settings-open');
    if (!opener && !modal.contains(link)) return;
    const url = new URL(link.href);
    if (url.origin !== window.location.origin || url.pathname !== listPath) return;
    event.preventDefault();
    if (busy || (opener && modal.open) || !canDiscard()) return;
    void open(url, opener ? link : undefined);
  });

  modal.addEventListener('cancel', (event) => {
    event.preventDefault();
    close();
  });
  modal.addEventListener('close', () => {
    if (modal.open) return;
    modal.replaceChildren();
    dirty = false;
    trigger?.focus({preventScroll: true});
    trigger = undefined;
    if (changed) {
      changed = false;
      refresh();
    }
  });
  function markDirty(event: Event) {
    if (event.target instanceof Element && event.target.closest('form[data-mail-settings-save]')) dirty = true;
  }
  modal.addEventListener('input', markDirty);
  modal.addEventListener('change', markDirty);
  modal.addEventListener('invalid', revealInvalidMailSetting, true);
  modal.addEventListener('submit', (event) => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    if (form.hasAttribute('data-mail-settings-receive')) {
      if (busy) event.preventDefault();
      else keepPosition();
      return;
    }
    const isTest = form.hasAttribute('data-mail-settings-test');
    if (!isTest && !form.hasAttribute('data-mail-settings-save')) return;
    event.preventDefault();
    if (busy) return;
    if (isTest && dirty) {
      error('请先保存更改，再测试连接。');
      return;
    }
    void submit(form, isTest);
  });
}
