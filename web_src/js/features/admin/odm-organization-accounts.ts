import {GET, request} from '../../modules/fetch.ts';

type Page<T> = {items: T[]; total: number; page: number; limit: number};
type AccountToken = {id: number; name: string; created_at: string; status: string; token?: string};
type Person = {id: number; name: string; full_name: string};
type Employee = {
  id: number; user_id: number; username: string; full_name: string; enabled: boolean;
  name: string; summary: string; skills: string; scenarios: string; notes: string;
};

function el<T extends Element = HTMLElement>(parent: ParentNode, selector: string): T {
  const node = parent.querySelector<T>(selector);
  if (!node) throw new Error(`Missing account management element: ${selector}`);
  return node;
}

function button(label: string, action: () => void): HTMLButtonElement {
  const node = document.createElement('button');
  node.type = 'button';
  node.className = 'ui mini basic button';
  node.textContent = label;
  node.addEventListener('click', action);
  return node;
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : '操作失败，请重试。';
}

export function initODMOrganizationAccounts(root: HTMLElement) {
  const base = root.getAttribute('data-organization')!;
  async function api<T>(path: string, method = 'GET', data?: Record<string, unknown>): Promise<T> {
    const response = method === 'GET' ? await GET(base + path) : await request(base + path, {method, data});
    if (!response.ok || response.redirected) {
      const value = await response.json().catch(() => null);
      throw new Error(value?.message || '操作失败，请确认管理员登录状态后重试。');
    }
    return response.status === 204 ? undefined as T : await response.json();
  }

  const person = el<HTMLDialogElement>(root, '[data-org-dialog="person"]');
  const personSave = el<HTMLButtonElement>(person, 'button[type="submit"]');
  const tokens = el<HTMLElement>(person, '[data-account-tokens]');
  const tokenRows = el<HTMLTableSectionElement>(tokens, '[data-token-rows]');
  const tokenMessage = el(tokens, '[data-token-message]');
  const tokenForm = el<HTMLFormElement>(tokens, '[data-token-create]');
  const createToken = el<HTMLButtonElement>(tokenForm, 'button[type="submit"]');
  const secretBox = el<HTMLElement>(tokens, '[data-token-secret]');
  const secret = el<HTMLInputElement>(tokens, '[data-token-value]');
  const tokenPrevious = el<HTMLButtonElement>(tokens, '[data-token-previous]');
  const tokenNext = el<HTMLButtonElement>(tokens, '[data-token-next]');
  const revoke = el<HTMLDialogElement>(root, '[data-token-revoke]');
  const revokeConfirm = el<HTMLButtonElement>(revoke, '[data-token-revoke-confirm]');
  const revokeError = el(revoke, '[data-token-revoke-error]');
  let userID = 0;
  let tokenPage = 1;
  let tokenGeneration = 0;
  let tokenBusy = false;
  let revokedToken: AccountToken | undefined;

  function clearSecret() {
    secret.value = '';
    secretBox.hidden = true;
  }

  function lockTokens(busy: boolean) {
    tokenBusy = busy;
    personSave.disabled = createToken.disabled = busy;
    revokeConfirm.disabled = busy;
  }

  async function loadTokens() {
    const current = ++tokenGeneration;
    const id = userID;
    tokenPrevious.disabled = tokenNext.disabled = true;
    tokenRows.replaceChildren();
    el(tokens, '[data-token-page]').textContent = '加载中…';
    try {
      const result = await api<Page<AccountToken>>(`/organization/users/${id}/tokens?page=${tokenPage}&limit=20`);
      if (current !== tokenGeneration || !person.open || userID !== id) return;
      const pages = Math.max(1, Math.ceil(result.total / result.limit));
      if (tokenPage > pages) {
        tokenPage = pages;
        await loadTokens();
        return;
      }
      for (const item of result.items) {
        const row = tokenRows.insertRow();
        for (const text of [item.name, new Date(item.created_at).toLocaleString(), item.status === 'active' ? '有效' : '账号不可用']) {
          row.insertCell().textContent = text;
        }
        row.insertCell().append(button('撤销', () => {
          if (tokenBusy || personSave.disabled) return;
          revokedToken = item;
          revokeError.textContent = '';
          el(revoke, '[data-token-revoke-description]').textContent = `确认撤销「${item.name}」？使用此 Token 的请求将无法再次认证。`;
          revoke.showModal();
        }));
      }
      if (!result.items.length) {
        const cell = tokenRows.insertRow().insertCell();
        cell.colSpan = 4;
        cell.textContent = '暂无 Token';
      }
      tokenPrevious.disabled = tokenPage <= 1;
      tokenNext.disabled = tokenPage >= pages;
      el(tokens, '[data-token-page]').textContent = `第 ${tokenPage} / ${pages} 页`;
    } catch (error) {
      if (current === tokenGeneration && person.open) {
        tokenMessage.textContent = errorText(error);
        el(tokens, '[data-token-page]').textContent = '加载失败';
      }
    }
  }

  tokenForm.addEventListener('submit', async (event) => {
    event.preventDefault();
    if (!userID || tokenBusy || personSave.disabled) return;
    lockTokens(true);
    tokenMessage.textContent = '';
    try {
      const name = el<HTMLInputElement>(tokenForm, '[name="name"]');
      const result = await api<AccountToken>(`/organization/users/${userID}/tokens`, 'POST', {name: name.value});
      clearSecret();
      secret.value = result.token || '';
      secretBox.hidden = false;
      secret.focus();
      secret.select();
      name.value = '';
      tokenMessage.textContent = 'Token 已创建，请立即复制。';
      tokenPage = 1;
      await loadTokens();
    } catch (error) {
      tokenMessage.textContent = errorText(error);
    } finally {
      lockTokens(false);
    }
  });
  el(tokens, '[data-token-copy]').addEventListener('click', async () => {
    if (!secret.value) return;
    try {
      await navigator.clipboard.writeText(secret.value);
      tokenMessage.textContent = 'Token 已复制。';
    } catch {
      secret.focus();
      secret.select();
      tokenMessage.textContent = '无法自动复制，请复制已选中的 Token。';
    }
  });
  revokeConfirm.addEventListener('click', async () => {
    if (!revokedToken || tokenBusy) return;
    lockTokens(true);
    try {
      await api(`/organization/users/${userID}/tokens/${revokedToken.id}`, 'DELETE');
      // A displayed secret may belong to this token; never leave it visible after revocation.
      clearSecret();
      revoke.close();
      tokenMessage.textContent = 'Token 已撤销。';
      await loadTokens();
    } catch (error) {
      revokeError.textContent = errorText(error);
    } finally {
      lockTokens(false);
    }
  });
  el(revoke, '[data-token-revoke-close]').addEventListener('click', () => { if (!tokenBusy) revoke.close(); });
  revoke.addEventListener('cancel', (event) => { if (tokenBusy) event.preventDefault(); });
  revoke.addEventListener('close', () => { revokedToken = undefined; });
  person.addEventListener('cancel', (event) => { if (tokenBusy) event.preventDefault(); });
  person.addEventListener('close', () => {
    userID = 0;
    tokenGeneration++;
    tokenRows.replaceChildren();
    clearSecret();
    tokenForm.reset();
    tokens.hidden = true;
  });
  for (const [node, step] of [[tokenPrevious, -1], [tokenNext, 1]] as const) {
    node.addEventListener('click', () => {
      if (tokenBusy || node.disabled) return;
      tokenPage += step;
      void loadTokens();
    });
  }

  const list = el<HTMLDialogElement>(root, '[data-digital-list]');
  const listRows = el<HTMLTableSectionElement>(list, '[data-digital-rows]');
  const listMessage = el(list, '[data-digital-list-message]');
  const listFilter = el<HTMLFormElement>(list, '[data-digital-filter]');
  const listPrevious = el<HTMLButtonElement>(list, '[data-digital-previous]');
  const listNext = el<HTMLButtonElement>(list, '[data-digital-next]');
  const edit = el<HTMLDialogElement>(root, '[data-digital-edit]');
  const editForm = el<HTMLFormElement>(edit, '[data-digital-form]');
  const editMessage = el(edit, '[data-digital-edit-message]');
  const employeeUser = el<HTMLSelectElement>(edit, '[name="user_id"]');
  const enabled = el<HTMLInputElement>(edit, '[name="enabled"]');
  const saveEmployee = el<HTMLButtonElement>(edit, '[data-digital-save]');
  const findUser = el<HTMLButtonElement>(edit, '[data-digital-user-find]');
  const userSearch = el<HTMLInputElement>(edit, '[data-digital-user-search]');
  const textFields = ['name', 'summary', 'skills', 'scenarios', 'notes'] as const;
  const employeeField = (name: string) => el<HTMLInputElement | HTMLTextAreaElement>(edit, `[name="${name}"]`);
  let listPage = 1;
  let listGeneration = 0;
  let listBusy = false;
  let editGeneration = 0;
  let editLoading = false;
  let editSaving = false;
  let editExisting = false;

  function employeeRequired() {
    employeeField('name').required = employeeField('skills').required = enabled.checked;
  }

  function fillEmployee(value?: Employee) {
    for (const name of textFields) employeeField(name).value = value?.[name] || '';
    enabled.checked = value?.enabled ?? true;
    employeeRequired();
  }

  function lockEmployee() {
    const busy = editLoading || editSaving;
    employeeUser.disabled = editExisting || editSaving;
    findUser.disabled = editSaving;
    saveEmployee.disabled = busy || !employeeUser.value;
    enabled.disabled = busy;
    for (const name of textFields) employeeField(name).disabled = busy;
  }

  async function loadEmployees() {
    const current = ++listGeneration;
    const q = el<HTMLInputElement>(listFilter, '[name="q"]').value;
    listRows.replaceChildren();
    listPrevious.disabled = listNext.disabled = true;
    el(list, '[data-digital-page]').textContent = '加载中…';
    try {
      const params = new URLSearchParams({q, page: String(listPage), limit: '20'});
      const result = await api<Page<Employee>>(`/organization/digital-employees?${params}`);
      if (current !== listGeneration || !list.open) return;
      const pages = Math.max(1, Math.ceil(result.total / result.limit));
      if (listPage > pages) {
        listPage = pages;
        await loadEmployees();
        return;
      }
      for (const item of result.items) {
        const row = listRows.insertRow();
        for (const text of [item.name || '未命名', `${item.full_name || item.username} · ${item.username}`, item.summary || '—', item.enabled ? '启用' : '停用']) {
          row.insertCell().textContent = text;
        }
        const actions = row.insertCell();
        actions.append(button('编辑', () => { if (!listBusy) openEmployee(item.user_id); }));
        if (item.enabled) {
          actions.append(button('停用', () => {
            if (listBusy) return;
            listBusy = true;
            listMessage.textContent = '';
            api(`/organization/users/${item.user_id}/digital-employee`, 'PATCH', {enabled: false})
              .then(() => { listMessage.textContent = '数字员工已停用。'; return loadEmployees(); })
              .catch((error) => { listMessage.textContent = errorText(error); })
              .finally(() => { listBusy = false; });
          }));
        }
      }
      if (!result.items.length) {
        const cell = listRows.insertRow().insertCell();
        cell.colSpan = 5;
        cell.textContent = '暂无数字员工，可选择现有用户进行设置。';
      }
      listPrevious.disabled = listPage <= 1;
      listNext.disabled = listPage >= pages;
      el(list, '[data-digital-page]').textContent = `第 ${listPage} / ${pages} 页 · 共 ${result.total} 项`;
    } catch (error) {
      if (current === listGeneration && list.open) {
        listMessage.textContent = errorText(error);
        el(list, '[data-digital-page]').textContent = '加载失败';
      }
    }
  }

  async function loadEmployee(id: number) {
    const current = ++editGeneration;
    editLoading = true;
    fillEmployee();
    editMessage.textContent = '加载中…';
    lockEmployee();
    try {
      const value = await api<Employee>(`/organization/users/${id}/digital-employee`);
      if (current !== editGeneration || !edit.open) return;
      employeeUser.replaceChildren(new Option(`${value.full_name || value.username} · ${value.username}`, String(id), true, true));
      fillEmployee(value);
      if (!value.id) {
        enabled.checked = true;
        employeeRequired();
      }
      editLoading = false;
      editMessage.textContent = '已加载此账号的数字员工资料。';
      lockEmployee();
    } catch (error) {
      if (current === editGeneration && edit.open) editMessage.textContent = errorText(error);
      // Keep saving disabled on failure, so an existing profile cannot be overwritten by blanks.
    }
  }

  async function searchUsers() {
    if (findUser.disabled) return;
    const current = editGeneration;
    findUser.disabled = true;
    try {
      const params = new URLSearchParams({q: userSearch.value, limit: '50', personnel_only: 'true'});
      const result = await api<Page<Person>>(`/organization/users?${params}`);
      if (current !== editGeneration || !edit.open) return;
      const selected = employeeUser.selectedOptions[0];
      const value = employeeUser.value;
      employeeUser.replaceChildren(new Option('请选择已有用户', ''));
      for (const user of result.items) employeeUser.add(new Option(`${user.full_name || user.name} · ${user.name}`, String(user.id)));
      if (selected?.value && !result.items.some((user) => String(user.id) === selected.value)) employeeUser.add(selected);
      employeeUser.value = value;
      editMessage.textContent = result.total > 50 ? '仅显示前 50 个结果，请输入更准确的关键词。' : result.total ? '请选择要设置的账号。' : '未找到匹配用户。';
    } catch (error) {
      if (current === editGeneration && edit.open) editMessage.textContent = errorText(error);
    } finally {
      findUser.disabled = editSaving;
      lockEmployee();
    }
  }

  function openEmployee(id = 0) {
    if (edit.open || listBusy) return;
    editGeneration++;
    editExisting = Boolean(id);
    editLoading = editSaving = false;
    fillEmployee();
    editMessage.textContent = '';
    userSearch.value = '';
    employeeUser.replaceChildren(new Option('请选择已有用户', ''));
    el<HTMLElement>(edit, '[data-digital-picker]').hidden = editExisting;
    edit.showModal();
    lockEmployee();
    if (id) void loadEmployee(id);
    else void searchUsers();
  }

  enabled.addEventListener('change', employeeRequired);
  employeeUser.addEventListener('change', () => {
    const id = Number(employeeUser.value);
    if (id) void loadEmployee(id);
    else {
      editGeneration++;
      editLoading = false;
      fillEmployee();
      lockEmployee();
    }
  });
  findUser.addEventListener('click', () => { void searchUsers(); });
  userSearch.addEventListener('keydown', (event) => {
    if (event.key === 'Enter') { event.preventDefault(); void searchUsers(); }
  });
  editForm.addEventListener('submit', async (event) => {
    event.preventDefault();
    if (editLoading || editSaving || !employeeUser.value) return;
    const id = Number(employeeUser.value);
    const data: Record<string, unknown> = {enabled: enabled.checked};
    for (const name of textFields) data[name] = employeeField(name).value;
    editSaving = true;
    lockEmployee();
    try {
      await api(`/organization/users/${id}/digital-employee`, 'PATCH', data);
      editSaving = false;
      edit.close();
      listMessage.textContent = '数字员工资料已保存。';
      void loadEmployees();
    } catch (error) {
      editMessage.textContent = errorText(error);
    } finally {
      editSaving = false;
      lockEmployee();
    }
  });
  edit.addEventListener('cancel', (event) => { if (editSaving) event.preventDefault(); });
  edit.addEventListener('close', () => { editGeneration++; });
  el(edit, '[data-digital-edit-close]').addEventListener('click', () => { if (!editSaving) edit.close(); });
  el(list, '[data-digital-new]').addEventListener('click', () => openEmployee());
  el(list, '[data-digital-list-close]').addEventListener('click', () => { if (!listBusy) list.close(); });
  list.addEventListener('cancel', (event) => { if (listBusy) event.preventDefault(); });
  list.addEventListener('close', () => { listGeneration++; });
  listFilter.addEventListener('submit', (event) => {
    event.preventDefault();
    listPage = 1;
    void loadEmployees();
  });
  for (const [node, step] of [[listPrevious, -1], [listNext, 1]] as const) {
    node.addEventListener('click', () => {
      if (node.disabled) return;
      listPage += step;
      void loadEmployees();
    });
  }
  el(root, '[data-digital-open]').addEventListener('click', () => {
    if (list.open) return;
    listPage = 1;
    listMessage.textContent = '';
    list.showModal();
    void loadEmployees();
  });

  return {
    showPerson(id: number) {
      userID = id;
      tokenPage = 1;
      tokenGeneration++;
      clearSecret();
      tokenMessage.textContent = '';
      tokenForm.reset();
      tokens.hidden = !id;
      if (id) void loadTokens();
    },
  };
}
