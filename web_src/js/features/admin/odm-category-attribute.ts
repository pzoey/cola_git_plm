
/**
 * ODM category attribute configuration.
 *
 * Handles attribute picker, search, adding and removing attributes.
 * The final configuration is submitted by the existing HTML form.
 */

export function initODMCategoryAttribute(): void {
  const modal = document.getElementById('attribute-picker-modal');
  const openButton = document.getElementById('open-attribute-picker');
  const closeButton = document.getElementById('close-attribute-picker');
  const cancelButton = document.getElementById('cancel-attribute-picker');
  const searchInput = document.getElementById('attribute-search') as HTMLInputElement | null;
  const pickerList = document.getElementById('attribute-picker-list');
  const tbody = document.getElementById('category-attribute-list');
  const count = document.getElementById('attribute-count');
  const message = document.getElementById('attribute-picker-message');

  // This function is also called on pages without ODM category configuration.
  if (!modal || !openButton || !closeButton || !cancelButton ||
      !searchInput || !pickerList || !tbody || !count || !message) {
    return;
  }

  // 当前分类类型：product 或 material
  const categoryType = tbody.dataset.categoryType;
  const isMaterial = categoryType === 'material';

  const showModal = () => {
    modal.style.display = 'block';
    searchInput.value = '';
    filterAttributes();
    searchInput.focus();
  };

  const hideModal = () => {
    modal.style.display = 'none';
  };

  const showMessage = (content: string) => {
    message.textContent = content;
    message.style.display = 'block';
  };

  const filterAttributes = () => {
    const keyword = searchInput.value.trim().toLowerCase();

    for (const item of pickerList.querySelectorAll<HTMLElement>('.attribute-picker-item')) {
      const name = (item.dataset.name || '').toLowerCase();
      const code = (item.dataset.code || '').toLowerCase();

      item.style.display = name.includes(keyword) || code.includes(keyword) ? 'flex' : 'none';
    }
  };

  const updateCount = () => {
    const rows = tbody.querySelectorAll('tr[data-attribute-id]');
    count.textContent = String(rows.length);

    const emptyRow = document.getElementById('empty-attribute-row');

    if (rows.length === 0 && !emptyRow) {
      const row = document.createElement('tr');
      row.id = 'empty-attribute-row';

      const cell = document.createElement('td');
      cell.colSpan = 9;
      cell.className = 'center aligned';
      cell.textContent = '暂无配置属性，请点击「选择属性」添加。';

      row.appendChild(cell);
      tbody.appendChild(row);
    } else if (rows.length > 0) {
      emptyRow?.remove();
    }
  };

  const createCell = (row: HTMLTableRowElement, content: string): HTMLTableCellElement => {
    const cell = document.createElement('td');
    cell.textContent = content;
    row.appendChild(cell);
    return cell;
  };

  const createCheckboxCell = (
    row: HTMLTableRowElement,
    name: string,
    checked: boolean,
  ) => {
    const cell = document.createElement('td');
    const checkbox = document.createElement('input');

    checkbox.type = 'checkbox';
    checkbox.name = name;
    checkbox.value = 'true';
    checkbox.checked = checked;

    cell.appendChild(checkbox);
    row.appendChild(cell);
  };

  const addAttribute = (item: HTMLElement) => {
    const id = item.dataset.id;
    if (!id) return;

    if (tbody.querySelector(`tr[data-attribute-id="${CSS.escape(id)}"]`)) {
      showMessage('该属性已经加入当前分类。');
      return;
    }

    document.getElementById('empty-attribute-row')?.remove();

    const row = document.createElement('tr');
    row.dataset.attributeId = id;

    // Attribute name and submitted ID.
    const nameCell = document.createElement('td');
    const name = document.createElement('strong');
    name.textContent = item.dataset.name || '';
    nameCell.appendChild(name);

    const hidden = document.createElement('input');
    hidden.type = 'hidden';
    hidden.name = 'attribute_id[]';
    hidden.value = id;
    nameCell.appendChild(hidden);

    row.appendChild(nameCell);

    createCell(row, item.dataset.code || '');
    createCell(row, item.dataset.type || '');

    // Value scope.
    const scopeCell = document.createElement('td');
    const scope = document.createElement('select');
    scope.name = `value_scope_${id}`;
    scope.className = 'ui dropdown';

    const scopeOptions = isMaterial
    ? [
        {value: 'material', label: '物料级'},
        ]
    : [
        {value: 'product', label: '产品级'},
        {value: 'version', label: '版本级'},
        ];

    for (const optionData of scopeOptions) {
      const option = document.createElement('option');
      option.value = optionData.value;
      option.textContent = optionData.label;
      scope.appendChild(option);
    }

    scopeCell.appendChild(scope);
    row.appendChild(scopeCell);

    createCheckboxCell(row, `required_${id}`, false);
    createCheckboxCell(row, `visible_${id}`, true);
    createCheckboxCell(row, `editable_${id}`, true);

    // Sort order.
    const sortCell = document.createElement('td');
    const sortInput = document.createElement('input');
    sortInput.type = 'number';
    sortInput.name = `sort_order_${id}`;
    sortInput.value = String(tbody.querySelectorAll('tr[data-attribute-id]').length + 1);
    sortInput.min = '1';
    sortInput.style.width = '65px';

    sortCell.appendChild(sortInput);
    row.appendChild(sortCell);

    // Remove button.
    const actionCell = document.createElement('td');
    actionCell.className = 'right aligned';

    const removeButton = document.createElement('button');
    removeButton.type = 'button';
    removeButton.className = 'ui mini basic button remove-attribute';
    removeButton.textContent = '移除';

    actionCell.appendChild(removeButton);
    row.appendChild(actionCell);

    tbody.appendChild(row);

    // Hide the selected item from the candidate list.
    item.style.display = 'none';

    message.style.display = 'none';
    updateCount();
  };

  // Open and close the picker.
  openButton.addEventListener('click', showModal);
  closeButton.addEventListener('click', hideModal);
  cancelButton.addEventListener('click', hideModal);

  modal.addEventListener('click', (event: MouseEvent) => {
    if (event.target === modal) hideModal();
  });

  document.addEventListener('keydown', (event: KeyboardEvent) => {
    if (event.key === 'Escape' && modal.style.display === 'block') {
      hideModal();
    }
  });

  // Search by attribute name or code.
  searchInput.addEventListener('input', filterAttributes);

  // Add selected attribute.
  pickerList.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('.select-attribute');
    if (!button) return;

    const item = button.closest<HTMLElement>('.attribute-picker-item');
    if (!item) return;

    addAttribute(item);
  });

  // Remove attribute from the current unsaved configuration.
  tbody.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('.remove-attribute');
    if (!button) return;

    const row = button.closest<HTMLTableRowElement>('tr[data-attribute-id]');
    if (!row) return;

    const id = row.dataset.attributeId;
    row.remove();

    if (id) {
      const item = pickerList.querySelector<HTMLElement>(
        `.attribute-picker-item[data-id="${CSS.escape(id)}"]`,
      );
      if (item) item.style.display = 'flex';
    }

    updateCount();
  });

  updateCount();
}
