// Private history only: GET the saved snapshot, never generate on panel open.
export type MailAIVersion = {id: string, created_at: string};
export type MailAIHistory<T> = {
  versions: MailAIVersion[], selected_id?: string, result?: T, request_token?: string, confirmed?: boolean, message?: string,
};

export async function getMailAIHistory<T>(raw: string, params: Record<string, string> = {}): Promise<MailAIHistory<T>> {
  const url = new URL(raw, window.location.href);
  if (url.origin !== window.location.origin) throw new Error('Invalid mail AI history address');
  for (const [key, value] of Object.entries(params)) {
    if (value) url.searchParams.set(key, value);
  }
  const response = await fetch(url, {headers: {Accept: 'application/json'}, cache: 'no-store', redirect: 'error'});
  const history = await response.json() as MailAIHistory<T>;
  if (!response.ok || !Array.isArray(history.versions)) throw new Error(history.message || '无法读取历史结果');
  return history;
}

export function renderMailAIVersions(target: HTMLSelectElement, versions: MailAIVersion[], selected = '') {
  target.replaceChildren();
  for (const [index, version] of versions.entries()) {
    const date = new Date(version.created_at);
    const timestamp = Number.isNaN(date.getTime()) ? '' : date.toLocaleString();
    target.append(new Option(index === 0 ? `最新 · ${timestamp}` : timestamp, version.id, false, version.id === selected));
  }
  target.hidden = !versions.length;
}
