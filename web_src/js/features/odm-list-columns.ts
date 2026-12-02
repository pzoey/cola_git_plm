type ListColumnsWindow = Window & {odmListColumnsBound?: boolean};

function columnItems(list: Element): HTMLLIElement[] {
  return Array.from(list.children).filter((el): el is HTMLLIElement => el instanceof HTMLLIElement);
}

function firstMovableIndex(items: HTMLLIElement[]): number {
  const index = items.findIndex((item) => !item.hasAttribute('data-odm-col-fixed'));
  return index < 0 ? items.length : index;
}

function syncColumnOrder(form: HTMLFormElement): void {
  const list = form.querySelector('ul');
  if (!list) return;
  const items = columnItems(list);
  const last = items.length - 1;
  const floor = firstMovableIndex(items);
  items.forEach((item, index) => {
    const pos = item.querySelector<HTMLInputElement>('input[name^="pos_"]');
    if (pos) pos.value = String(index + 1);
    const fixed = item.hasAttribute('data-odm-col-fixed');
    item.querySelectorAll<HTMLButtonElement>('[data-odm-col-move]').forEach((button) => {
      const action = button.getAttribute('data-odm-col-move');
      button.disabled = fixed ||
        ((action === 'top' || action === 'up') && index <= floor) ||
        ((action === 'bottom' || action === 'down') && index >= last);
    });
  });
}

function moveColumn(button: HTMLButtonElement): void {
  if (button.disabled) return;
  const item = button.closest('li');
  const form = button.closest<HTMLFormElement>('form[data-odm-columns]');
  if (!item || !form || item.hasAttribute('data-odm-col-fixed') || !item.parentElement) return;
  const items = columnItems(item.parentElement);
  const index = items.indexOf(item);
  const floor = firstMovableIndex(items);
  const action = button.getAttribute('data-odm-col-move');
  let to = index;
  if (action === 'up') to = index - 1;
  else if (action === 'down') to = index + 1;
  else if (action === 'top') to = floor;
  else if (action === 'bottom') to = items.length - 1;
  else return;
  if (to < floor || to > items.length - 1 || to === index) return;
  if (to > index) items[to].after(item);
  else items[to].before(item);
  syncColumnOrder(form);
}

// Reorder column-setting rows immediately. The same binding is also in
// csp_events.tmpl so the buttons work before a frontend rebuild.
export function initODMListColumns(): void {
  const win = window as ListColumnsWindow;
  if (win.odmListColumnsBound) return;
  win.odmListColumnsBound = true;

  document.addEventListener('click', (event) => {
    const target = event.target instanceof Element ? event.target : null;
    const button = target?.closest<HTMLButtonElement>('[data-odm-col-move]');
    if (!button || !button.closest('form[data-odm-columns]')) return;
    event.preventDefault();
    moveColumn(button);
  });

  document.querySelectorAll<HTMLFormElement>('form[data-odm-columns]').forEach(syncColumnOrder);
}
