import {attachSearchBox, type SearchResult} from '../modules/search.ts';

const {appSubUrl} = window.config;

type CustomerSearchResponse = {data: Array<{id: number; name: string; code: string}>};

export function initODMSearchCustomerBox(): void {
  const box = document.querySelector<HTMLElement>('#search-customer-box');
  if (!box) return;

  const valueInput = box.querySelector<HTMLInputElement>('input[name="customer_id"]');
  const url = `${appSubUrl}/odm/customers/search?q={query}`;

  attachSearchBox(box, url, (response: CustomerSearchResponse, query) => {
    const items: SearchResult[] = [];
    const queryUpper = query.toUpperCase();
    for (const item of response.data ?? []) {
      const result: SearchResult = {
        title: item.name,
        description: item.code,
        value: String(item.id),
      };
      const codeUpper = (item.code ?? '').toUpperCase();
      const nameUpper = (item.name ?? '').toUpperCase();
      if (queryUpper === codeUpper || queryUpper === nameUpper) items.unshift(result);
      else items.push(result);
    }
    return items;
  }, {valueInput});

  const form = box.closest('form');
  form?.addEventListener('submit', (event) => {
    if (valueInput && !valueInput.value) {
      event.preventDefault();
      const hint = box.parentElement?.querySelector('.js-customer-search-hint');
      if (hint) {
        hint.classList.add('text', 'red');
        hint.textContent = '请从下拉列表中选择客户，仅输入名称不会提交。';
      }
    }
  });
}
