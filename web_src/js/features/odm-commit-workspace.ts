
import {showModal, hideModal} from '../modules/modal.ts';

export function initODMCommitWorkspace(): void {
  const changeList = document.getElementById('workspace-change-list');
  if (!changeList) return;

  const bomWorkspace = document.getElementById('odm-bom-workspace');
  const editor = document.getElementById('bom-editor-modal') as HTMLDialogElement | null;
  const picker = document.getElementById('bom-material-picker') as HTMLDialogElement | null;
  const form = document.getElementById('bom-editor-form') as HTMLFormElement | null;

  const title = document.getElementById('bom-editor-title');
  const materialID = document.getElementById('bom-material-id') as HTMLInputElement | null;
  const materialDisplay = document.getElementById('bom-material-display') as HTMLInputElement | null;
  const quantity = document.getElementById('bom-quantity') as HTMLInputElement | null;
  const unit = document.getElementById('bom-unit') as HTMLSelectElement | null;
  const remark = document.getElementById('bom-remark') as HTMLTextAreaElement | null;
  const search = document.getElementById('bom-material-search') as HTMLInputElement | null;

  // 文件和 BOM 操作统一处理确认。
  document.addEventListener('submit', (event: SubmitEvent) => {
    const target = event.target;
    if (!(target instanceof HTMLFormElement)) return;

    const message = target.getAttribute('data-confirm');
    if (message && !window.confirm(message)) {
      event.preventDefault();
    }
  });

  // 当前为工程资料 Tab 时，不需要初始化 BOM 交互。
  if (!bomWorkspace || !editor || !picker || !form || !title ||
      !materialID || !materialDisplay || !quantity || !unit || !remark || !search) {
    return;
  }

  const createURL = bomWorkspace.getAttribute('data-create-url')!;
  const updateURL = bomWorkspace.getAttribute('data-update-url')!;

  const openEditor = (operation: 'create' | 'update', button?: HTMLButtonElement) => {
    unit.querySelector('[data-legacy-unit]')?.remove();
    form.reset();

    if (operation === 'create') {
      title.textContent = '新增 BOM 物料';
      form.action = createURL;

      materialID.value = '';
      materialDisplay.value = '';
      quantity.value = '';
      unit.value = '';
      remark.value = '';
    } else {
      if (!button) return;

      const bomID = button.getAttribute('data-bom-id');
      if (!bomID) return;

      title.textContent = '修改 BOM 物料';
      form.action = updateURL.replace('{bom_id}', encodeURIComponent(bomID));

      materialID.value = button.getAttribute('data-material-id')!;
      materialDisplay.value =
        `${button.getAttribute('data-material-code')} - ${button.getAttribute('data-material-name')}`;

      quantity.value = button.getAttribute('data-quantity')!;
      const savedUnit = button.getAttribute('data-unit') ?? '';
      if (savedUnit && !Array.from(unit.options).some((option) => option.value === savedUnit)) {
        const label = button.getAttribute('data-unit-label') || savedUnit;
        const option = new Option(`${label}（当前值）`, savedUnit);
        option.setAttribute('data-legacy-unit', '');
        unit.add(option);
      }
      unit.value = savedUnit;
      remark.value = button.getAttribute('data-remark')!;
    }

    showModal(editor);
  };

  const filterMaterials = () => {
    const keyword = search.value.trim().toLowerCase();

    for (const row of picker.querySelectorAll<HTMLElement>('.bom-material-row')) {
      const content = [
        row.getAttribute('data-code'),
        row.getAttribute('data-name'),
        row.getAttribute('data-category'),
        row.getAttribute('data-spec'),
      ].join(' ').toLowerCase();

      row.hidden = !content.includes(keyword);
    }
  };

  // BOM 工作区操作按钮。
  bomWorkspace.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('[data-action]');
    if (!button) return;

    switch (button.getAttribute('data-action')) {
      case 'bom-create':
        openEditor('create');
        break;
      case 'bom-update':
        openEditor('update', button);
        break;
    }
  });

  // BOM 编辑弹窗操作。
  editor.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>('[data-action]');
    if (!button) return;

    switch (button.getAttribute('data-action')) {
      case 'bom-pick-material':
        search.value = '';
        filterMaterials();
        showModal(picker);
        break;

      case 'bom-save':
        if (!materialID.value) {
          materialDisplay.focus();
          return;
        }

        if (form.reportValidity()) {
          form.requestSubmit();
        }
        break;
    }
  });

  // 物料选择弹窗。
  picker.addEventListener('click', (event: MouseEvent) => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    const button = target.closest<HTMLButtonElement>(
      '[data-action="bom-select-material"]',
    );
    if (!button) return;

    const row = button.closest<HTMLElement>('.bom-material-row');
    if (!row) return;

    materialID.value = row.getAttribute('data-id')!;
    materialDisplay.value =
      `${row.getAttribute('data-code')} - ${row.getAttribute('data-name')}`;

    unit.value = row.getAttribute('data-unit')!;

    hideModal(picker);
  });

  // 物料搜索。
  search.addEventListener('input', filterMaterials);
}
