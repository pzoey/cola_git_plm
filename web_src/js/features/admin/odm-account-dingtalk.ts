import {GET, request} from '../../modules/fetch.ts';

type Binding = {
  id: number; name: string; job_number: string; employment_status: string;
  departments: {id: number; name: string}[];
};
type Page = {items: Binding[]; total: number; page: number; limit: number};

function el<T extends Element = HTMLElement>(parent: ParentNode, selector: string): T {
  const node = parent.querySelector<T>(selector);
  if (!node) throw new Error('Missing account binding element: ' + selector);
  return node;
}

export function initODMAccountDingTalk(root: HTMLElement, changed: (id: number) => Promise<void>) {
  const base = root.dataset.organization!;
  const person = el<HTMLDialogElement>(root, '[data-org-dialog="person"]');
  const personSave = el<HTMLButtonElement>(person, 'button[type="submit"]');
  const section = el<HTMLElement>(person, '[data-account-dingtalk]');
  const summary = el(section, '[data-account-dingtalk-summary]');
  const open = el<HTMLButtonElement>(section, '[data-account-dingtalk-open]');
  const dialog = el<HTMLDialogElement>(root, '[data-account-dingtalk-picker]');
  const form = el<HTMLFormElement>(dialog, '[data-binding-search]');
  const query = el<HTMLInputElement>(form, '[name="q"]');
  const rows = el<HTMLTableSectionElement>(dialog, '[data-binding-rows]');
  const message = el(dialog, '[data-binding-message]');
  const current = el(dialog, '[data-binding-current]');
  const previous = el<HTMLButtonElement>(dialog, '[data-binding-previous]');
  const next = el<HTMLButtonElement>(dialog, '[data-binding-next]');
  const clear = el<HTMLButtonElement>(dialog, '[data-binding-clear]');
  let userID = 0;
  let binding: Binding | null = null;
  let page = 1;
  let keyword = '';
  let generation = 0;
  let saving = false;
  let loadingBinding = false;

  const errorText = (error: unknown) => error instanceof Error ? error.message : '操作失败，请重试。';
  const description = (item: Binding | null) => item
    ? item.name + ' · ' + (item.departments.map((d) => d.name).join('、') || '未分配部门') +
      (item.employment_status === 'active' ? '' : '（已离职）')
    : '未绑定钉钉账号';

  async function api<T>(suffix: string, data?: Record<string, unknown>): Promise<T> {
    const path = base + '/organization/users/' + userID + '/dingtalk' + suffix;
    const response = data ? await request(path, {method: 'POST', data}) : await GET(path);
    if (!response.ok || response.redirected) {
      const value = await response.json().catch(() => null);
      throw new Error(value?.message || '账号绑定操作失败，请确认管理员登录状态。');
    }
    return response.status === 204 ? undefined as T : await response.json();
  }

  async function loadBinding() {
    const id = userID;
    const version = ++generation;
    loadingBinding = true;
    open.disabled = true;
    summary.textContent = '正在读取绑定信息…';
    try {
      const result = await api<{binding: Binding | null}>('');
      if (id !== userID || version !== generation) return;
      binding = result.binding;
      summary.textContent = description(binding);
      current.textContent = '当前绑定：' + description(binding);
      clear.disabled = !binding;
    } catch (error) {
      if (id === userID && version === generation) summary.textContent = errorText(error);
    } finally {
      if (id === userID && version === generation) {
        loadingBinding = false;
        open.disabled = false;
      }
    }
  }

  async function loadCandidates() {
    const version = ++generation;
    const id = userID;
    rows.replaceChildren();
    previous.disabled = next.disabled = true;
    message.textContent = '搜索中…';
    try {
      const params = new URLSearchParams({q: keyword, page: String(page)});
      const result = await api<Page>('/candidates?' + params);
      if (version !== generation || id !== userID || !dialog.open) return;
      for (const item of result.items) {
        const row = rows.insertRow();
        for (const value of [item.name, item.job_number || '—', item.departments.map((d) => d.name).join('、') || '未分配部门']) {
          row.insertCell().textContent = value;
        }
        const choose = document.createElement('button');
        choose.type = 'button';
        choose.className = 'ui mini primary basic button';
        choose.textContent = item.id === binding?.id ? '已绑定' : '选择并绑定';
        choose.disabled = item.id === binding?.id;
        choose.addEventListener('click', () => { void saveBinding(item.id); });
        row.insertCell().append(choose);
      }
      message.textContent = result.items.length ? '请选择与当前账户对应的钉钉账号。' : '未找到可绑定的账号，请核对搜索内容或在系统集成中同步通讯录。';
      previous.disabled = page <= 1;
      next.disabled = page * result.limit >= result.total;
      el(dialog, '[data-binding-page]').textContent = '第 ' + page + ' 页';
    } catch (error) {
      if (version === generation && id === userID) message.textContent = errorText(error);
    }
  }

  async function saveBinding(employeeID: number) {
    if (saving || !userID || personSave.disabled) return;
    saving = true;
    generation++;
    personSave.disabled = true;
    for (const node of dialog.querySelectorAll<HTMLButtonElement>('button')) node.disabled = true;
    let saved = false;
    try {
      await api('', {employee_id: employeeID});
      saved = true;
      await loadBinding();
      await changed(userID);
      dialog.close();
    } catch (error) {
      message.textContent = (saved ? '绑定已保存，页面刷新失败：' : '') + errorText(error);
    } finally {
      saving = false;
      personSave.disabled = false;
      for (const node of dialog.querySelectorAll<HTMLButtonElement>('button')) node.disabled = false;
      clear.disabled = !binding;
      previous.disabled = next.disabled = true;
    }
  }

  open.addEventListener('click', () => {
    if (!userID || saving || loadingBinding || personSave.disabled) return;
    page = 1; keyword = ''; form.reset(); rows.replaceChildren();
    current.textContent = '当前绑定：' + description(binding);
    message.textContent = '输入信息搜索需要绑定的账号。';
    el(dialog, '[data-binding-page]').textContent = '';
    previous.disabled = next.disabled = true;
    clear.disabled = !binding;
    dialog.showModal();
  });
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    if (saving) return;
    keyword = query.value.trim();
    if (!keyword) { message.textContent = '请输入姓名、工号、手机号或邮箱。'; return; }
    page = 1;
    void loadCandidates();
  });
  previous.addEventListener('click', () => { if (!saving && keyword) { page--; void loadCandidates(); } });
  next.addEventListener('click', () => { if (!saving && keyword) { page++; void loadCandidates(); } });
  clear.addEventListener('click', () => { if (binding) void saveBinding(0); });
  el(dialog, '[data-binding-close]').addEventListener('click', () => { if (!saving) dialog.close(); });
  dialog.addEventListener('cancel', (event) => { if (saving) event.preventDefault(); });
  dialog.addEventListener('close', () => { generation++; });
  person.addEventListener('cancel', (event) => { if (saving) event.preventDefault(); });
  person.addEventListener('close', () => {
    userID = 0; generation++; binding = null; section.hidden = true;
    if (dialog.open) dialog.close();
  });

  return {
    showPerson(id: number) {
      userID = id; binding = null; generation++;
      section.hidden = !id;
      if (id) void loadBinding();
    },
  };
}
