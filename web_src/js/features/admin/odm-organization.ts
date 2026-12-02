import {GET, request} from '../../modules/fetch.ts';
import {initODMOrganizationAccounts} from './odm-organization-accounts.ts';
import {dingTalkGet, type DingTalkConfig} from './odm-dingtalk.ts';
import {initODMAccountDingTalk} from './odm-account-dingtalk.ts';

type Department = {
  id: number;
  parent_id: number;
  leader_user_id: number;
  leader_name: string;
  code: string;
  name: string;
  sort_order: number;
  status: 'active' | 'disabled';
  description: string;
  member_count: number;
  source_type: string;
  children: Department[];
};

type Person = {
  user_type: number;
  id: number;
  name: string;
  full_name: string;
  email: string;
  avatar_url?: string;
  account_active: boolean;
  prohibit_login: boolean;
  is_management: boolean;
  department_id: number;
  department_name: string;
  supervisor_user_id: number;
  supervisor_name: string;
  employment_status: 'active' | 'resigned';
  job_number: string;
  title: string;
  mobile: string;
  leading_departments?: Department[];
  source_type?: string;
  dingtalk_employee_id: number;
  dingtalk_name: string;
  dingtalk_job_number: string;
  dingtalk_title: string;
  dingtalk_mobile: string;
  dingtalk_email: string;
};

type PeoplePage = {items: Person[]; total: number; page: number; limit: number};
type Scope = 'all' | 'unassigned' | number;
type PersonMode = 'create' | 'existing' | 'edit';

function nameOf(person: Person): string {
  return person.full_name || person.name;
}

async function readResponse<T>(response: Response): Promise<T> {
  if (!response.ok || response.redirected) {
    const error = await response.json().catch(() => null);
    throw new Error(error?.message || '操作失败，请确认管理员登录状态后重试。');
  }
  if (response.status === 204) return undefined as T;
  return await response.json();
}

function element<T extends Element = HTMLElement>(parent: ParentNode, selector: string): T {
  const match = parent.querySelector<T>(selector);
  if (!match) throw new Error(`Missing organization page element: ${selector}`);
  return match;
}

export function initODMOrganization() {
  const container = document.querySelector<HTMLElement>('[data-organization]');
  if (!container) return;
  const root = container;
  const url = root.dataset.organization;
  const integrationURL = root.dataset.dingtalk!;
  let organizationReadOnly = true;
  const nodes = new Map<number, Department>();
  const selected = new Set<number>();
  const expanded = new Set<number>();
  const filter = element<HTMLFormElement>(root, '[data-people-filter]');
  const treeSearch = element<HTMLInputElement>(root, '[data-tree-search]');
  const message = element<HTMLElement>(root, '[data-org-message]');
  const selectAll = element<HTMLInputElement>(root, '[data-org-select-all]');
  const batchButton = element<HTMLButtonElement>(root, '[data-org-action="batch"]');
  const previous = element<HTMLButtonElement>(root, '[data-org-action="previous"]');
  const next = element<HTMLButtonElement>(root, '[data-org-action="next"]');
  const rows = element<HTMLTableSectionElement>(root, '[data-people-rows]');
  const dialogs = {
    department: element<HTMLDialogElement>(root, '[data-org-dialog="department"]'),
    person: element<HTMLDialogElement>(root, '[data-org-dialog="person"]'),
    batch: element<HTMLDialogElement>(root, '[data-org-dialog="batch"]'),
    delete: element<HTMLDialogElement>(root, '[data-org-dialog="delete"]'),
  };

  const accountTools = initODMOrganizationAccounts(root);
  const bindingTools = initODMAccountDingTalk(root, bindingChanged);

  let departments: Department[] = [];
  let scope: Scope = 'all';
  let people: Person[] = [];
  let page = 1;
  let generation = 0;
  let opening = false;
  let dialogGeneration = 0;
  let departmentID = 0;
  let editedPersonID = 0;
  let personMode: PersonMode = 'create';

  const get = async <T>(path: string): Promise<T> => readResponse<T>(await GET(url + path));
  const write = async (path: string, method: string, data?: Record<string, unknown>) => {
    await readResponse(await request(url + path, {method, data}));
  };

  function showError(error: unknown, target = message) {
    target.textContent = error instanceof Error ? error.message : '操作失败。';
    target.hidden = false;
  }

  function selectionChanged() {
    selectAll.disabled = organizationReadOnly || people.length === 0;
    selectAll.checked = people.length > 0 && people.every((person) => selected.has(person.id));
    selectAll.indeterminate = selected.size > 0 && !selectAll.checked;
    batchButton.disabled = organizationReadOnly || selected.size === 0;
  }

  function selectScope(value: Scope) {
    scope = value;
    page = 1;
    renderTree();
    loadPeople().catch(showError);
  }

  function scopeButton(label: string, value: Scope) {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'ui mini basic button';
    button.textContent = label;
    button.setAttribute('aria-current', String(scope === value));
    button.addEventListener('click', () => selectScope(value));
    return button;
  }

  function renderTree() {
    for (const button of root.querySelectorAll<HTMLElement>('[data-org-scope]')) {
      button.setAttribute('aria-current', String(scope === button.dataset.orgScope));
    }
    const q = treeSearch.value.trim().toLocaleLowerCase();
    function branch(department: Department): HTMLElement | null {
      const children = department.children.map(branch).filter((child) => child !== null);
      if (q && !children.length && !`${department.name} ${department.code}`.toLocaleLowerCase().includes(q)) return null;
      const status = department.status === 'disabled' ? '（停用）' : '';
      const button = scopeButton(`${department.name}${status} · ${department.member_count}`, department.id);
      if (!children.length) {
        const leaf = document.createElement('div');
        leaf.className = 'odm-organization-leaf';
        leaf.append(button);
        return leaf;
      }
      const details = document.createElement('details');
      details.open = Boolean(q) || expanded.has(department.id);
      details.addEventListener('toggle', () => {
        if (q) return;
        if (details.open) expanded.add(department.id);
        else expanded.delete(department.id);
      });
      const summary = document.createElement('summary');
      summary.append(button);
      details.append(summary, ...children);
      return details;
    }
    const tree = element<HTMLElement>(root, '[data-tree]');
    const branches = departments.map(branch).filter((child) => child !== null);
    tree.replaceChildren(...branches);
    if (!branches.length) tree.textContent = q ? '未找到匹配部门' : '暂无部门';
  }

  function renderPeople() {
    rows.replaceChildren();
    for (const person of people) {
      const row = rows.insertRow();
      // The resignation dialog of the page template reads the ticked row's id.
      row.dataset.userId = String(person.id);
      const cell = row.insertCell();
      const checkbox = document.createElement('input');
      checkbox.type = 'checkbox';
      checkbox.checked = selected.has(person.id);
      checkbox.disabled = organizationReadOnly;
      checkbox.setAttribute('aria-label', `选择 ${nameOf(person)}`);
      checkbox.addEventListener('change', () => {
        if (checkbox.checked) selected.add(person.id);
        else selected.delete(person.id);
        selectionChanged();
      });
      cell.append(checkbox);
      function detailButton(label: string) {
        const button = document.createElement('button');
        button.type = 'button';
        button.className = 'ui mini basic button';
        button.textContent = label;
        button.addEventListener('click', () => {
          if (person.user_type !== 0) {
            window.location.assign(root.dataset.accountsUrl + '/' + person.id);
          } else {
            runOpen(() => openPerson('edit', person.id));
          }
        });
        return button;
      }
      row.insertCell().append(detailButton(nameOf(person)));
      for (const value of [
        person.name, person.department_name || '未分配', person.supervisor_name || '—', person.email,
        person.employment_status === 'resigned' ? '离职' : '在职',
        person.prohibit_login ? '禁止登录' : person.account_active ? '已激活' : '未激活',
        person.is_management ? '是' : '否',
      ]) row.insertCell().textContent = value;
      row.insertCell().textContent = person.user_type !== 0 ? '—' : person.dingtalk_employee_id ? (person.dingtalk_name || '已绑定') : '未绑定';
      row.insertCell().append(detailButton('详情'));
    }
    if (!people.length) {
      const empty = rows.insertRow().insertCell();
      empty.colSpan = 11;
      empty.textContent = '暂无账户';
    }
    selectionChanged();
  }

  function renderHeading(total: number) {
    const department = typeof scope === 'number' ? nodes.get(scope) : undefined;
    element(root, '[data-org-title]').textContent = department?.name || (scope === 'unassigned' ? '未分配部门' : '全部账户');
    element(root, '[data-org-summary]').textContent = department
      ? `负责人 ${department.leader_name || '未设置'} · 本部门 ${department.member_count} 人 · 当前结果 ${total} 人`
      : `当前结果 ${total} 人`;
    element<HTMLElement>(root, '[data-department-actions]').hidden = !department || organizationReadOnly || department.source_type === 'dingtalk';
    element(root, '[data-org-action="toggle-department"]').textContent = department?.status === 'disabled' ? '启用' : '停用';
  }

  async function loadPeople() {
    const current = ++generation;
    selected.clear();
    people = [];
    rows.replaceChildren();
    selectionChanged();
    previous.disabled = next.disabled = true;
    const pageInfo = element(root, '[data-page-info]');
    pageInfo.textContent = '加载中…';
    renderHeading(0);
    const form = new FormData(filter);
    const params = new URLSearchParams({
      q: String(form.get('q') ?? ''),
      employment_status: String(form.get('employment_status') ?? ''),
      descendants: String(form.has('descendants')),
      page: String(page),
    });
    if (typeof scope === 'number') params.set('department_id', String(scope));
    if (scope === 'unassigned') params.set('unassigned', 'true');
    let result: PeoplePage;
    try {
      result = await get<PeoplePage>(`/organization/users?${params}`);
    } catch (error) {
      if (current !== generation) return;
      pageInfo.textContent = '加载失败';
      throw error;
    }
    if (current !== generation) return;
    const pages = Math.max(1, Math.ceil(result.total / result.limit));
    if (page > pages) {
      page = pages;
      await loadPeople();
      return;
    }
    people = result.items;
    renderPeople();
    renderHeading(result.total);
    previous.disabled = page <= 1;
    next.disabled = page >= pages;
    pageInfo.textContent = `第 ${page} / ${pages} 页`;
  }

  async function refresh() {
    departments = await get<Department[]>('/departments');
    nodes.clear();
    function index(list: Department[]) {
      for (const department of list) {
        nodes.set(department.id, department);
        index(department.children);
      }
    }
    index(departments);
    if (typeof scope === 'number' && !nodes.has(scope)) scope = 'all';
    renderTree();
    await loadPeople();
  }

  const input = (dialog: HTMLDialogElement, name: string) => element<HTMLInputElement>(dialog, `input[name="${name}"]`);
  const select = (dialog: HTMLDialogElement, name: string) => element<HTMLSelectElement>(dialog, `select[name="${name}"]`);

  // Supervisor, employment status, job number, title and mobile are maintained in PLM
  // even when DingTalk is enabled; DingTalk values are shown only as a reference.
  function fillLocalFields(dialog: HTMLDialogElement, current?: Person) {
    input(dialog, 'job_number').value = current?.job_number ?? '';
    input(dialog, 'title').value = current?.title ?? '';
    input(dialog, 'mobile').value = current?.mobile ?? '';
    const reference = element<HTMLElement>(dialog, '[data-dingtalk-reference]');
    reference.hidden = !current?.dingtalk_employee_id;
    reference.textContent = '';
    if (current?.dingtalk_employee_id) {
      reference.textContent = `钉钉参考（仅供参考，保存不会写回钉钉）：工号 ${current.dingtalk_job_number || '—'} · ` +
        `职位 ${current.dingtalk_title || '—'} · 手机 ${current.dingtalk_mobile || '—'} · 邮箱 ${current.dingtalk_email || '—'}`;
    }
  }
  const dialogError = (dialog: HTMLDialogElement) => element<HTMLElement>(dialog, '[data-dialog-error]');

  function populateDepartments(field: HTMLSelectElement, selectedID: number, forParent = false, excludeID = 0) {
    field.replaceChildren(new Option(forParent ? '根部门' : '未分配部门', '0'));
    function append(list: Department[], depth: number) {
      for (const department of list) {
        if (department.id === excludeID) continue;
        const inactive = department.status === 'disabled';
        if (forParent || !inactive || department.id === selectedID) {
          const option = new Option(`${'　'.repeat(depth)}${department.name}${inactive ? '（停用）' : ''}`, String(department.id));
          field.add(option);
        }
        append(department.children, depth + 1);
      }
    }
    append(departments, 0);
    field.value = String(selectedID);
    if (!field.value) field.value = '0';
  }

  function setPicker(field: HTMLSelectElement, id = 0, label = '') {
    field.replaceChildren(new Option(field.required ? '请选择用户' : '不设置', field.required ? '' : '0'));
    if (id) field.add(new Option(label || `用户 #${id}`, String(id), true, true));
    const picker = field.closest('[data-person-picker]');
    if (picker) element<HTMLInputElement>(picker, '[data-picker-search]').value = '';
  }

  function openDialog(dialog: HTMLDialogElement) {
    dialogGeneration++;
    dialogError(dialog).hidden = true;
    dialog.showModal();
  }

  async function openDepartment(mode: 'new-root' | 'new-child' | 'edit-department') {
    const dialog = dialogs.department;
    departmentID = mode === 'edit-department' && typeof scope === 'number' ? scope : 0;
    const current = departmentID ? await get<Department>(`/departments/${departmentID}`) : undefined;
    const parent = current?.parent_id ?? (mode === 'new-child' && typeof scope === 'number' ? scope : 0);
    element(dialog, '[data-dialog-title]').textContent = current ? '编辑部门' : mode === 'new-root' ? '新增根部门' : '新增下级部门';
    input(dialog, 'code').value = current?.code ?? '';
    input(dialog, 'name').value = current?.name ?? '';
    input(dialog, 'sort_order').value = String(current?.sort_order ?? 0);
    element<HTMLTextAreaElement>(dialog, 'textarea[name="description"]').value = current?.description ?? '';
    select(dialog, 'status').value = current?.status ?? 'active';
    populateDepartments(select(dialog, 'parent_id'), parent, true, departmentID);
    setPicker(select(dialog, 'leader_user_id'), current?.leader_user_id, current?.leader_name);
    openDialog(dialog);
  }

  async function openPerson(mode: PersonMode, id = 0) {
    const dialog = dialogs.person;
    const current = mode === 'edit' ? await get<Person>(`/organization/users/${id}`) : undefined;
    personMode = mode;
    editedPersonID = id;
    element(dialog, '[data-dialog-title]').textContent = mode === 'edit' ? '账户详情' : mode === 'create' ? '新增账户' : '添加已有用户';
    const existing = mode === 'existing';
    element<HTMLElement>(dialog, '[data-account-fields]').hidden = existing;
    element<HTMLElement>(dialog, '[data-existing-field]').hidden = !existing;
    element<HTMLElement>(dialog, '[data-relations-fields]').hidden = existing;
    element<HTMLElement>(dialog, '[data-password-field]').hidden = mode !== 'create';
    element<HTMLElement>(dialog, '[data-status-fields]').hidden = mode !== 'edit';
    element<HTMLElement>(dialog, '[data-management-field]').hidden = existing;
    const username = input(dialog, 'username');
    username.value = current?.name ?? '';
    username.readOnly = mode === 'edit';
    username.disabled = existing;
    const email = input(dialog, 'email');
    email.value = current?.email ?? '';
    email.disabled = existing;
    input(dialog, 'full_name').value = current?.full_name ?? '';
    const password = input(dialog, 'password');
    password.value = '';
    password.required = mode === 'create';
    password.disabled = mode !== 'create';
    input(dialog, 'account_active').checked = current?.account_active ?? true;
    input(dialog, 'prohibit_login').checked = current?.prohibit_login ?? false;
    input(dialog, 'is_management').checked = current?.is_management ?? false;
    const avatar = element<HTMLImageElement>(dialog, '[data-person-avatar]');
    avatar.hidden = !current?.avatar_url;
    if (current?.avatar_url) avatar.src = current.avatar_url;
    else avatar.removeAttribute('src');
    const leading = element<HTMLElement>(dialog, '[data-leading-departments]');
    leading.hidden = mode !== 'edit';
    leading.textContent = `负责部门 ${current?.leading_departments?.map((department) => department.name).join('、') || '无'}`;

    const existingField = select(dialog, 'user_id');
    existingField.disabled = !existing;
    existingField.required = existing;
    setPicker(existingField);
    setPicker(select(dialog, 'supervisor_user_id'), current?.supervisor_user_id, current?.supervisor_name);
    select(dialog, 'employment_status').value = current?.employment_status ?? 'active';
    const targetDepartment = current?.department_id ?? (typeof scope === 'number' && nodes.get(scope)?.status === 'active' ? scope : 0);
    populateDepartments(select(dialog, 'department_id'), targetDepartment);
    select(dialog, 'department_id').disabled = false;
    for (const name of ['supervisor_user_id', 'employment_status']) select(dialog, name).disabled = false;
    fillLocalFields(dialog, current);
    element<HTMLElement>(dialog, '[data-relations-fields]').hidden = existing;
    openDialog(dialog);
    accountTools.showPerson(mode === 'edit' ? id : 0);
    bindingTools.showPerson(mode === 'edit' ? id : 0);
    const advanced = element<HTMLAnchorElement>(dialog, '[data-account-advanced]');
    advanced.hidden = mode !== 'edit';
    advanced.href = root.dataset.accountsUrl + '/' + id + '/edit';
  }

  function runOpen(action: () => Promise<void>) {
    if (opening) return;
    opening = true;
    message.textContent = '';
    action().catch(showError).finally(() => { opening = false; });
  }

  function submit(dialog: HTMLDialogElement, action: (form: FormData) => Promise<void>) {
    const form = element<HTMLFormElement>(dialog, 'form');
    const button = element<HTMLButtonElement>(form, 'button[type="submit"], button:not([type])');
    form.addEventListener('submit', async (event) => {
      event.preventDefault();
      if (button.disabled) return;
      button.disabled = true;
      dialogError(dialog).hidden = true;
      try {
        await action(new FormData(form));
        dialog.close();
        message.textContent = '操作成功。';
        await refresh();
      } catch (error) {
        showError(error, dialog.open ? dialogError(dialog) : message);
      } finally {
        button.disabled = false;
      }
    });
    dialog.addEventListener('cancel', (event) => {
      if (button.disabled) event.preventDefault();
    });
    element(dialog, '[data-dialog-close]').addEventListener('click', () => {
      if (!button.disabled) dialog.close();
    });
  }

  for (const picker of root.querySelectorAll<HTMLElement>('[data-person-picker]')) {
    const button = element<HTMLButtonElement>(picker, '[data-picker-find]');
    const query = element<HTMLInputElement>(picker, '[data-picker-search]');
    const field = element<HTMLSelectElement>(picker, 'select');
    const dialog = picker.closest('dialog');
    if (!dialog) continue;
    const find = async () => {
      if (button.disabled) return;
      const dialogAtStart = dialogGeneration;
      button.disabled = true;
      dialogError(dialog).hidden = true;
      try {
        const params = new URLSearchParams({q: query.value.trim(), limit: '50', personnel_only: 'true'});
        const result = await get<PeoplePage>(`/organization/${picker.dataset.personPicker}?${params}`);
        if (!dialog.open || dialogAtStart !== dialogGeneration) return;
        const original = field.selectedOptions[0];
        field.replaceChildren(new Option(field.required ? '请选择用户' : '不设置', field.required ? '' : '0'));
        const items = result.items.filter((person) => field.name !== 'supervisor_user_id' || person.id !== editedPersonID);
        for (const person of items) field.add(new Option(`${nameOf(person)} · ${person.name}`, String(person.id)));
        if (original?.value && original.value !== '0' && !items.some((person) => String(person.id) === original.value)) field.add(original);
        if (original) field.value = original.value;
        if (!items.length) showError(new Error('未找到符合条件的人员。'), dialogError(dialog));
      } catch (error) {
        if (dialog.open && dialogAtStart === dialogGeneration) showError(error, dialogError(dialog));
      } finally {
        button.disabled = false;
      }
    };
    button.addEventListener('click', find);
    query.addEventListener('keydown', (event) => {
      if (event.key === 'Enter') {
        event.preventDefault();
        find();
      }
    });
  }

  submit(dialogs.department, async (form) => {
    const data = {
      code: form.get('code'), name: form.get('name'), parent_id: Number(form.get('parent_id')),
      leader_user_id: Number(form.get('leader_user_id')), sort_order: Number(form.get('sort_order')),
      status: form.get('status'), description: form.get('description'),
    };
    await write(departmentID ? `/departments/${departmentID}` : '/departments', departmentID ? 'PATCH' : 'POST', data);
  });
  submit(dialogs.person, async (form) => {
    const department = {department_id: Number(form.get('department_id'))};
    if (personMode === 'existing') {
      await write(`/organization/users/${Number(form.get('user_id'))}`, 'PATCH', department);
      return;
    }
    const data = {
      ...department,
      supervisor_user_id: Number(form.get('supervisor_user_id')), employment_status: form.get('employment_status'),
      job_number: form.get('job_number'), title: form.get('title'), mobile: form.get('mobile'),
      full_name: form.get('full_name'), email: form.get('email'),
    };
    if (personMode === 'create') {
      await write('/organization/users', 'POST', {
        ...data, username: form.get('username'), password: form.get('password'), is_management: form.has('is_management'),
      });
    } else {
      await write(`/organization/users/${editedPersonID}/account`, 'PATCH', {
        ...data, account_active: form.has('account_active'), prohibit_login: form.has('prohibit_login'),
        is_management: form.has('is_management'),
      });
    }
  });
  submit(dialogs.batch, async (form) => {
    await write('/organization/users/batch-department', 'POST', {
      user_ids: [...selected], department_id: Number(form.get('department_id')),
    });
  });
  submit(dialogs.delete, async () => {
    await write(`/departments/${departmentID}`, 'DELETE');
    scope = 'all';
    page = 1;
  });

  treeSearch.addEventListener('input', renderTree);
  filter.addEventListener('submit', (event) => {
    event.preventDefault();
    page = 1;
    loadPeople().catch(showError);
  });
  selectAll.addEventListener('change', () => {
    selected.clear();
    if (selectAll.checked) for (const person of people) selected.add(person.id);
    renderPeople();
  });
  for (const button of root.querySelectorAll<HTMLButtonElement>('[data-org-scope]')) {
    button.addEventListener('click', () => selectScope(button.dataset.orgScope === 'unassigned' ? 'unassigned' : 'all'));
  }
  for (const button of root.querySelectorAll<HTMLButtonElement>('[data-org-action]')) {
    button.addEventListener('click', () => {
      const department = typeof scope === 'number' ? nodes.get(scope) : undefined;
      switch (button.dataset.orgAction) {
        case 'new-root':
        case 'new-child':
        case 'edit-department': {
          const mode = button.dataset.orgAction;
          runOpen(() => openDepartment(mode));
          break;
        }
        case 'toggle-department':
          if (department && !button.disabled) {
            button.disabled = true;
            write(`/departments/${department.id}`, 'PATCH', {status: department.status === 'active' ? 'disabled' : 'active'})
              .then(() => {
                message.textContent = '部门状态已更新。';
                return refresh();
              }).catch(showError).finally(() => { button.disabled = false; });
          }
          break;
        case 'delete-department':
          if (department) {
            departmentID = department.id;
            element(dialogs.delete, '[data-delete-description]').textContent = `确认删除部门「${department.name}」？`;
            openDialog(dialogs.delete);
          }
          break;
        case 'new-person':
          runOpen(() => openPerson('create'));
          break;
        case 'add-existing':
          runOpen(() => openPerson('existing'));
          break;
        case 'batch':
          element(dialogs.batch, '[data-batch-count]').textContent = `已选择 ${selected.size} 人`;
          populateDepartments(select(dialogs.batch, 'department_id'), department?.status === 'active' ? department.id : 0);
          openDialog(dialogs.batch);
          break;
        case 'previous':
        case 'next':
          page += button.dataset.orgAction === 'next' ? 1 : -1;
          loadPeople().catch(showError);
          break;
      }
    });
  }

  async function bindingChanged(id: number) {
    await refresh();
    if (!dialogs.person.open || editedPersonID !== id) return;
    const current = await get<Person>(`/organization/users/${id}`);
    populateDepartments(select(dialogs.person, 'department_id'), current.department_id);
    setPicker(select(dialogs.person, 'supervisor_user_id'), current.supervisor_user_id, current.supervisor_name);
    select(dialogs.person, 'employment_status').value = current.employment_status;
    select(dialogs.person, 'department_id').disabled = false;
    for (const name of ['supervisor_user_id', 'employment_status']) select(dialogs.person, name).disabled = false;
    fillLocalFields(dialogs.person, current);
    element<HTMLElement>(dialogs.person, '[data-relations-fields]').hidden = false;
    element(dialogs.person, '[data-leading-departments]').textContent = `负责部门 ${current.leading_departments?.map((d) => d.name).join('、') || '无'}`;
  }

  const updateAuthority = async () => {
    const config = await dingTalkGet<DingTalkConfig>(integrationURL + '/settings');
    organizationReadOnly = config.enabled;
    for (const action of ['new-root', 'new-child', 'add-existing', 'batch']) {
      element<HTMLElement>(root, '[data-org-action="' + action + '"]').hidden = organizationReadOnly;
    }
  };
  updateAuthority().then(refresh).catch(showError);
}
