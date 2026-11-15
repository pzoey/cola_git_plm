import {showModal, hideModal} from '../modules/modal.ts';

export function initODMCommitWorkspace(): void {
  const workspace = document.getElementById('odm-bom-workspace');
  if (!workspace) return;

  const editor = document.getElementById('bom-editor-modal') as HTMLDialogElement | null;
  const picker = document.getElementById('bom-material-picker') as HTMLDialogElement | null;
  const form = document.getElementById('bom-editor-form') as HTMLFormElement | null;
  const title = document.getElementById('bom-editor-title');
  const materialID = document.getElementById('bom-material-id') as HTMLInputElement | null;
  const materialDisplay = document.getElementById('bom-material-display') as HTMLInputElement | null;
  const quantity = document.getElementById('bom-quantity') as HTMLInputElement | null;
  const unit = document.getElementById('bom-unit') as HTMLInputElement | null;
  const remark = document.getElementById('bom-remark') as HTMLTextAreaElement | null;
  const search = document.getElementById('bom-material-search') as HTMLInputElement | null;

  if (!editor || !picker || !form || !title || !materialID ||
      !materialDisplay || !quantity || !unit || !remark || !search) return;

  const createURL = workspace.dataset.createUrl;
  const updateURL = workspace.dataset.updateUrl;

  if (!createURL || !updateURL) return;

  const openEditor = (operation: 'create' | 'update', button?: HTMLButtonElement) => {
    form.reset();

    if (operation === 'create') {
      title.textContent = '新增 BOM 物料';
      form.action = createURL;
      materialID.value = '';
      materialDisplay.value = '';
      materialDisplay.readOnly = true;
      quantity.value = '';
      unit.value = '';
      remark.value = '';
    } else {
      if (!button) return;

      const bomID = button.dataset.bomId;
      if (!bomID) return;

      title.textContent = '修改 BOM 物料';
      form.action = updateURL.replace('{bom_id}', encodeURIComponent(bomID));

      materialID.value = button.dataset.materialId || '';
      materialDisplay.value =
        `${button.dataset.materialCode || ''} - ${button.dataset.materialName || ''}`;

      quantity.value = button.dataset.quantity || '';
      unit.value = button.dataset.unit || '';
      remark.value = button.dataset.remark || '';
    }

    showModal(editor);
  };

  const filterMaterials = () => {
    const keyword = search.value.trim().toLowerCase();

    for (const row of document.querySelectorAll<HTMLElement>('.bom-material-row')) {
      const content = [
        row.dataset.code,
        row.dataset.name,
        row.dataset.category,
        row.dataset.spec,
      ].join(' ').toLowerCase();

      row.hidden = !content.includes(keyword);
    }
  };

  workspace.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('[data-action]');
    if (!button) return;

    switch (button.dataset.action) {
      case 'bom-create':
        openEditor('create');
        break;
      case 'bom-update':
        openEditor('update', button);
        break;
    }
  });

  editor.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('[data-action]');
    if (!button) return;

    switch (button.dataset.action) {
      case 'bom-pick-material':
        search.value = '';
        filterMaterials();
        showModal(picker);
        break;
      case 'bom-save':
        if (form.reportValidity()) form.requestSubmit();
        break;
    }
  });

  picker.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('[data-action="bom-select-material"]');
    if (!button) return;

    const row = button.closest<HTMLElement>('.bom-material-row');
    if (!row) return;

    materialID.value = row.dataset.id || '';
    materialDisplay.value = `${row.dataset.code || ''} - ${row.dataset.name || ''}`;
    unit.value = row.dataset.unit || '';

    hideModal(picker);
  });

  search.addEventListener('input', filterMaterials);

  // 统一处理危险操作确认，不在模板中使用内联 onsubmit。
  workspace.addEventListener('submit', (event: SubmitEvent) => {
    const target = event.target;
    if (!(target instanceof HTMLFormElement)) return;

    const message = target.dataset.confirm;
    if (message && !window.confirm(message)) {
      event.preventDefault();
    }
  });
}