
import {showModal, hideModal} from '../modules/modal.ts';

export function initODMCommitWorkspace(): void {
  const changeList = document.getElementById('workspace-change-list');

  const bomWorkspace = document.getElementById('odm-bom-workspace');
  if (!changeList && !bomWorkspace) return;
  const editor = document.getElementById('bom-editor-modal') as HTMLDialogElement | null;
  const picker = document.getElementById('bom-material-picker') as HTMLDialogElement | null;
  const form = document.getElementById('bom-editor-form') as HTMLFormElement | null;

  const title = document.getElementById('bom-editor-title');
  const materialID = document.getElementById('bom-material-id') as HTMLInputElement | null;
  const materialDisplay = document.getElementById('bom-material-display') as HTMLInputElement | null;
  const quantity = document.getElementById('bom-quantity') as HTMLInputElement | null;
  const unit = document.getElementById('bom-unit') as HTMLSelectElement | null;
  const estimatedPrice = document.querySelector<HTMLInputElement>('#bom-estimated-unit-price');
  const materialMode = document.querySelector<HTMLInputElement>('#bom-material-mode');
  const existingMaterial = document.getElementById('bom-existing-material');
  const newMaterial = document.querySelector<HTMLFieldSetElement>('#bom-new-material');
  const newCategory = document.querySelector<HTMLSelectElement>('#bom-new-material-category');
  const schemaFields = document.getElementById('bom-new-material-schema');
  const switchMode = editor?.querySelector<HTMLButtonElement>('[data-action="bom-switch-material-mode"]');
  const pickButton = editor?.querySelector<HTMLButtonElement>('[data-action="bom-pick-material"]');
  const remark = document.getElementById('bom-remark') as HTMLTextAreaElement | null;
  const search = document.getElementById('bom-material-search') as HTMLInputElement | null;

  // 文件和 BOM 操作统一处理确认。
  if (changeList) {
    document.addEventListener('submit', (event: SubmitEvent) => {
      const target = event.target;
      if (!(target instanceof HTMLFormElement)) return;

      const message = target.getAttribute('data-confirm');
      if (message && !window.confirm(message)) {
        event.preventDefault();
      }
    });
  }

  // 产品详情的草稿 BOM 和工程工作区共用编辑器。
  if (!bomWorkspace || !editor || !picker || !form || !title ||
      !materialID || !materialDisplay || !quantity || !unit || !remark || !search || !estimatedPrice || !materialMode || !existingMaterial) {
    return;
  }

  const createURL = bomWorkspace.getAttribute('data-create-url')!;
  const updateURL = bomWorkspace.getAttribute('data-update-url')!;

  let schemaRequest = 0;
  const loadCategoryFields = async () => {
    if (!newCategory || !schemaFields) return;
    const request = ++schemaRequest;
    const categoryID = newCategory.value;
    newCategory.setCustomValidity('');
    schemaFields.replaceChildren();
    if (!categoryID) return;
    newCategory.setCustomValidity('正在加载分类字段，请稍候');
    schemaFields.textContent = '正在加载分类字段…';
    try {
      const url = new URL(bomWorkspace.dataset.materialFieldsUrl!, window.location.href);
      url.searchParams.set('version_id', String(new FormData(form).get('version_id') ?? ''));
      url.searchParams.set('category_id', categoryID);
      const response = await fetch(url);
      if (!response.ok || response.redirected) throw new Error('material schema unavailable');
      const doc = new DOMParser().parseFromString(await response.text(), 'text/html');
      if (request !== schemaRequest) return;
      const fields = doc.querySelector('.odm-schema-form');
      schemaFields.replaceChildren(...(fields ? [fields] : []));
      newCategory.setCustomValidity('');
    } catch {
      if (request !== schemaRequest) return;
      schemaFields.textContent = '分类字段加载失败，请重新选择分类后再试。';
      newCategory.setCustomValidity('请重新选择分类以加载字段');
    }
  };
  newCategory?.addEventListener('change', loadCategoryFields);

  const setMaterialMode = (mode: 'existing' | 'new') => {
    materialMode.value = mode;
    const create = mode === 'new';
    existingMaterial.hidden = create;
    materialDisplay.disabled = create;
    if (newMaterial) {
      newMaterial.hidden = !create;
      newMaterial.disabled = !create;
    }
    if (switchMode) switchMode.textContent = create ? '从物料库选择' : '新建物料';
    if (create) {
      materialID.value = '';
      materialDisplay.value = '';
    }
  };

  const openEditor = (operation: 'create' | 'update', button?: HTMLButtonElement) => {
    unit.querySelector('[data-legacy-unit]')?.remove();
    form.reset();
    schemaRequest++;
    schemaFields?.replaceChildren();
    newCategory?.setCustomValidity('');
    setMaterialMode('existing');
    estimatedPrice.value = '';
    if (switchMode) switchMode.hidden = operation !== 'create';
    if (pickButton) pickButton.hidden = operation !== 'create';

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
      estimatedPrice.value = button.getAttribute('data-estimated-unit-price') ?? '';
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
      case 'bom-switch-material-mode':
        if (form.action !== new URL(createURL, window.location.href).href) return;
        setMaterialMode(materialMode.value === 'new' ? 'existing' : 'new');
        if (materialMode.value === 'new' && newCategory?.value && newCategory.validationMessage) void loadCategoryFields();
        break;

      case 'bom-pick-material':
        search.value = '';
        filterMaterials();
        showModal(picker);
        break;

      case 'bom-save':
        if (form.reportValidity()) {
          form.requestSubmit();
        }
        break;
    }
  });

  form.addEventListener('submit', (event) => {
    if (materialMode.value === 'existing' && !materialID.value) {
      event.preventDefault();
      showModal(picker);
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
