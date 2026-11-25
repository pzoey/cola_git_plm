import {GET, request} from '../../modules/fetch.ts';

export type DingTalkConfig = {
  corp_id: string; client_id: string; agent_id: string;
  enabled: boolean; has_secret: boolean; revision: number;
};
export type DingTalkPerson = {
  id: number; name: string; external_user_id: string; union_id: string;
  mobile: string; email: string; title: string; job_number: string;
  plm_user_id: number | null; plm_username: string;
  employment_status: string; sync_status: string; last_synced_at: string | null;
  departments: {id: number; name: string}[];
};
type SyncLog = {
  id: number; status: string; trigger: string; started_at: string; finished_at: string | null;
  departments: number; people: number; added: number; updated: number; disabled: number; message: string;
};

export async function dingTalkResponse<T>(response: Response): Promise<T> {
  if (!response.ok || response.redirected) {
    const error = await response.json().catch(() => null);
    throw new Error(error?.message || '钉钉集成操作失败，请确认管理员登录状态。');
  }
  if (response.status === 204) return undefined as T;
  return await response.json();
}

export const dingTalkGet = async <T>(url: string): Promise<T> => dingTalkResponse<T>(await GET(url));
const post = async <T>(url: string, data: Record<string, unknown> = {}): Promise<T> =>
  dingTalkResponse<T>(await request(url, {method: 'POST', data}));
const errorText = (error: unknown) => error instanceof Error ? error.message : '操作失败，请重试。';
const timeText = (value: string | null) => value ? new Date(value).toLocaleString() : '—';

export function initODMDingTalk() {
  const settings = document.querySelector<HTMLElement>('[data-dingtalk-settings]');
  if (settings) {
    const base = settings.dataset.dingtalkSettings!;
    const form = settings.querySelector<HTMLFormElement>('[data-dingtalk-config]')!;
    const message = settings.querySelector<HTMLElement>('[data-dingtalk-message]')!;
    const test = settings.querySelector<HTMLButtonElement>('[data-dingtalk-test]')!;
    let revision = -1;
    const field = (name: string) => form.elements.namedItem(name) as HTMLInputElement;
    const load = async () => {
      const config = await dingTalkGet<DingTalkConfig>(base + '/settings');
      revision = config.revision;
      for (const name of ['corp_id', 'client_id', 'agent_id'] as const) field(name).value = config[name];
      field('enabled').checked = config.enabled;
      field('client_secret').value = '';
      settings.querySelector<HTMLElement>('[data-secret-status]')!.textContent =
        config.has_secret ? '已设置；留空保留现有密钥' : '尚未设置';
    };
    const buttons = () => form.querySelectorAll<HTMLButtonElement>('button');
    const ready = load().catch((error) => { message.textContent = errorText(error); });
    form.addEventListener('submit', async (event) => {
      event.preventDefault();
      if (revision < 0) { message.textContent = '配置尚未加载，请刷新后重试。'; return; }
      for (const button of buttons()) button.disabled = true;
      try {
        const data = Object.fromEntries(new FormData(form));
        const result = await post<{batch_id: number; message: string}>(base + '/settings', {
          ...data, enabled: field('enabled').checked, revision,
        });
        field('client_secret').value = '';
        message.textContent = result.message || (result.batch_id ? '配置已保存，全量同步已开始。' : '配置已保存。');
        await load();
        document.dispatchEvent(new Event('odm-dingtalk-started'));
      } catch (error) {
        message.textContent = errorText(error);
      } finally {
        for (const button of buttons()) button.disabled = false;
      }
    });
    test.addEventListener('click', async () => {
      test.disabled = true;
      try {
        await ready;
        const result = await post<{corp_id: string; name: string}>(base + '/test');
        settings.querySelector<HTMLElement>('[data-enterprise-info]')!.textContent =
          result.name + ' · CorpId（配置值）：' + result.corp_id;
        message.textContent = '连接成功，通讯录根部门读取正常。';
      } catch (error) { message.textContent = errorText(error); }
      finally { test.disabled = false; }
    });
  }
  for (const panel of document.querySelectorAll<HTMLElement>('[data-dingtalk-sync]')) {
    const base = panel.dataset.dingtalkSync!;
    const summary = panel.querySelector<HTMLElement>('[data-sync-summary]')!;
    const rows = panel.querySelector<HTMLTableSectionElement>('[data-sync-logs]')!;
    const start = panel.querySelector<HTMLButtonElement>('[data-dingtalk-start]')!;
    const previous = panel.querySelector<HTMLButtonElement>('[data-sync-previous]')!;
    const next = panel.querySelector<HTMLButtonElement>('[data-sync-next]')!;
    let page = 1;
    let generation = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let lastSuccess = 0;
    const load = async () => {
      const current = ++generation;
      clearTimeout(timer);
      const [logs, config] = await Promise.all([
        dingTalkGet<SyncLog[]>(base + '/logs?page=' + page),
        dingTalkGet<DingTalkConfig>(base + '/settings'),
      ]);
      if (current !== generation) return;
      start.disabled = !config.enabled || (page === 1 && logs[0]?.status === 'running');
      if (page === 1) {
        const latest = logs[0];
        const state = {running: '同步中', success: '成功', failed: '失败'};
        summary.textContent = (config.enabled ? '已启用 · ' : '未启用 · ') + (latest
          ? '最近同步：' + timeText(latest.started_at) + ' · ' + (state[latest.status as keyof typeof state] || latest.status) + ' · ' + latest.message
          : '尚无同步记录');
        if (latest?.status === 'success' && latest.id !== lastSuccess) {
          lastSuccess = latest.id;
          document.dispatchEvent(new Event('odm-dingtalk-synced'));
        }
      }
      rows.replaceChildren();
      for (const log of logs) {
        const row = rows.insertRow();
        const state = {running: '同步中', success: '成功', failed: '失败'};
        const trigger = {manual: '手动', scheduled: '定时', configuration: '配置启用'};
        for (const value of [log.id, timeText(log.started_at), timeText(log.finished_at),
          trigger[log.trigger as keyof typeof trigger] || log.trigger,
          state[log.status as keyof typeof state] || log.status, log.departments, log.people, log.added, log.updated, log.disabled, log.message]) {
          row.insertCell().textContent = String(value);
        }
      }
      if (!logs.length) {
        const cell = rows.insertRow().insertCell();
        cell.colSpan = 11; cell.textContent = '暂无同步记录';
      }
      previous.disabled = page <= 1;
      next.disabled = logs.length < 25;
      panel.querySelector<HTMLElement>('[data-sync-page]')!.textContent = '第 ' + page + ' 页';
      if (page === 1 && logs[0]?.status === 'running') {
        timer = setTimeout(() => { if (panel.isConnected) refresh(); }, 5000);
      }
    };
    const refresh = () => { load().catch((error) => { summary.textContent = errorText(error); }); };
    panel.querySelector('[data-dingtalk-refresh]')!.addEventListener('click', refresh);
    previous.addEventListener('click', () => { page--; refresh(); });
    next.addEventListener('click', () => { page++; refresh(); });
    start.addEventListener('click', async () => {
      start.disabled = true;
      try {
        const result = await post<{batch_id: number}>(base + '/sync');
        page = 1;
        summary.textContent = '全量同步已开始，批次 #' + result.batch_id;
        refresh();
      } catch (error) { summary.textContent = errorText(error); start.disabled = false; }
    });
    document.addEventListener('odm-dingtalk-started', () => { page = 1; refresh(); });
    refresh();
  }
}

export async function openDingTalkPerson(root: HTMLElement, id: number, refresh: () => Promise<void>) {
  const base = root.dataset.dingtalk!;
  const person = await dingTalkGet<DingTalkPerson>(base + '/people/' + id);
  const dialog = root.querySelector<HTMLDialogElement>('[data-dingtalk-person]')!;
  const details = dialog.querySelector<HTMLElement>('[data-directory-details]')!;
  const message = dialog.querySelector<HTMLElement>('[data-directory-message]')!;
  const account = dialog.querySelector<HTMLSelectElement>('[name="plm_user_id"]')!;
  const query = dialog.querySelector<HTMLInputElement>('[data-directory-account-search]')!;
  const search = dialog.querySelector<HTMLButtonElement>('[data-directory-account-find]')!;
  const save = dialog.querySelector<HTMLButtonElement>('[data-directory-bind]')!;
  const close = dialog.querySelector<HTMLButtonElement>('[data-directory-close]')!;
  details.replaceChildren();
  for (const [label, value] of [
    ['姓名', person.name], ['钉钉 userId', person.external_user_id], ['UnionID', person.union_id],
    ['工号', person.job_number], ['职务', person.title], ['手机号', person.mobile], ['邮箱', person.email],
    ['所属部门', person.departments.map((d) => d.name).join('、')],
    ['状态', person.employment_status === 'active' ? '在职' : '已离职或不在企业通讯录'],
    ['数据来源', '钉钉'], ['同步状态', person.sync_status === 'synced' ? '已同步' : '本次通讯录未出现'],
    ['最后同步', timeText(person.last_synced_at)],
  ]) {
    const term = document.createElement('dt'); term.textContent = label;
    const description = document.createElement('dd'); description.textContent = value || '—';
    details.append(term, description);
  }
  account.replaceChildren(new Option('不关联 PLM 账号', '0'));
  if (person.plm_user_id) account.add(new Option(person.plm_username || '用户 #' + person.plm_user_id, String(person.plm_user_id), true, true));
  query.value = ''; message.textContent = ''; save.disabled = false;
  const controller = new AbortController();
  dialog.addEventListener('close', () => controller.abort(), {once: true});
  close.addEventListener('click', () => { if (!save.disabled) dialog.close(); }, {signal: controller.signal});
  search.addEventListener('click', async () => {
    search.disabled = true;
    try {
      const result = await dingTalkGet<{items: {id: number; name: string; full_name: string}[]}>(
        root.dataset.organization + '/organization/candidates?q=' + encodeURIComponent(query.value));
      if (controller.signal.aborted) return;
      const selected = account.value;
      const selectedText = account.selectedOptions[0]?.textContent || '';
      account.replaceChildren(new Option('不关联 PLM 账号', '0'));
      for (const user of result.items) account.add(new Option((user.full_name || user.name) + '（' + user.name + '）', String(user.id)));
      if (selected !== '0' && ![...account.options].some((option) => option.value === selected)) account.add(new Option(selectedText, selected));
      account.value = selected;
      message.textContent = '请核对账号后手动选择并保存。';
    } catch (error) { if (!controller.signal.aborted) message.textContent = errorText(error); }
    finally { search.disabled = false; }
  }, {signal: controller.signal});
  save.addEventListener('click', async () => {
    save.disabled = true;
    try {
      await post(base + '/people/' + id + '/binding', {user_id: Number(account.value)});
      message.textContent = '身份关联已保存。';
      await refresh();
    } catch (error) { message.textContent = errorText(error); }
    finally { save.disabled = false; }
  }, {signal: controller.signal});
  dialog.addEventListener('cancel', (event) => { if (save.disabled) event.preventDefault(); }, {signal: controller.signal});
  dialog.showModal();
}
