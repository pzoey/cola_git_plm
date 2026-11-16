import {GET} from '../modules/fetch.ts';

interface ProductAttribute {
  attribute_id: number;
  attribute_name: string;
  data_type: string;
  unit: string;
  required: boolean;
  visible: boolean;
  editable: boolean;
  default_value: string | null;
  options: {label: string; value: string}[] | null;
}

export function initODMProductCreate(): void {
  // All three business forms prevent accidental double submission.
  const forms = document.querySelectorAll<HTMLFormElement>('.odm-product-wizard-form');
  for (const form of forms) {
    let submitting = false;
    form.addEventListener('submit', (event) => {
      if (submitting || form.getAttribute('data-attributes-ready') === 'false') {
        event.preventDefault();
        return;
      }
      submitting = true;
      for (const button of form.querySelectorAll<HTMLButtonElement>('button[type="submit"]')) {
        button.disabled = true;
      }
    });
    window.addEventListener('pageshow', () => {
      submitting = false;
      for (const button of form.querySelectorAll<HTMLButtonElement>('button[type="submit"]')) {
        button.disabled = form.getAttribute('data-attributes-ready') === 'false';
      }
    });
  }

  const categorySelect = document.getElementById('product-category') as HTMLSelectElement | null;
  const containers = document.querySelectorAll<HTMLElement>('[data-product-attributes-scope]');
  if (!categorySelect || !containers.length) return;
  const form = categorySelect.closest('form');
  if (!form) return;
  let generation = 0;
  let attributesReady = true;

  const setSubmitEnabled = (enabled: boolean) => {
    attributesReady = enabled;
    form.setAttribute('data-attributes-ready', String(enabled));
    for (const button of form.querySelectorAll<HTMLButtonElement>('button[type="submit"]')) {
      button.disabled = !enabled;
    }
  };
  form.addEventListener('submit', (event) => {
    if (!attributesReady) event.preventDefault();
  });

  const renderMessage = (container: HTMLElement, message: string, type = 'info') => {
    const element = document.createElement('div');
    element.className = `ui ${type} message`;
    element.textContent = message;
    container.replaceChildren(element);
  };

  const renderAttributes = (container: HTMLElement, attributes: ProductAttribute[], scope: string) => {
    container.replaceChildren();
    if (!attributes.length) {
      renderMessage(container, '当前分类未配置此类可见属性。');
      return;
    }
    for (const attr of attributes) {
      if (!attr.visible) continue;
      const field = document.createElement('div');
      field.className = attr.required ? 'required field' : 'field';
      const label = document.createElement('label');
      label.textContent = attr.attribute_name + (attr.unit ? `（${attr.unit}）` : '');
      field.appendChild(label);

      let input: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
      if (attr.data_type === 'textarea') {
        input = document.createElement('textarea');
        input.rows = 3;
      } else if (['select', 'multi_select', 'boolean'].includes(attr.data_type)) {
        input = document.createElement('select');
        input.multiple = attr.data_type === 'multi_select';
        if (!input.multiple) input.add(new Option('请选择', ''));
        const options = attr.data_type === 'boolean'
          ? [{label: '是', value: 'true'}, {label: '否', value: 'false'}]
          : attr.options || [];
        for (const option of options) input.add(new Option(option.label, option.value));
      } else {
        input = document.createElement('input');
        const types: Record<string, string> = {
          number: 'number', date: 'date', datetime: 'datetime-local', url: 'url',
        };
        input.type = types[attr.data_type] || 'text';
        if (input.type === 'number') input.step = 'any';
      }
      input.name = `${scope === 'version' ? 'version_attributes' : 'attributes'}[${attr.attribute_id}]`;
      input.required = attr.required;
      input.disabled = !attr.editable;
      let defaults: string[] = [];
      if (attr.default_value) {
        try {
          const parsed: unknown = JSON.parse(attr.default_value);
          defaults = (Array.isArray(parsed) ? parsed : [parsed]).map(String);
        } catch {
          defaults = [attr.default_value];
        }
      }
      if (input instanceof HTMLSelectElement) {
        for (const option of input.options) option.selected = defaults.includes(option.value);
      } else {
        input.value = defaults[0] || '';
      }
      field.appendChild(input);
      container.appendChild(field);
    }
  };

  const loadAttributes = async () => {
    const requestGeneration = ++generation;
    const categoryID = categorySelect.value;
    setSubmitEnabled(false);
    if (!categoryID) {
      for (const container of containers) {
        renderMessage(container, '请选择产品分类，系统将自动加载对应属性。');
      }
      return;
    }
    for (const container of containers) renderMessage(container, '正在加载属性…');
    try {
      const urlTemplate = categorySelect.getAttribute('data-attributes-url');
      if (!urlTemplate) throw new Error('缺少属性查询接口地址');
      const loaded = await Promise.all(Array.from(containers, async (container) => {
        const scope = container.getAttribute('data-product-attributes-scope') || 'product';
        const url = `${urlTemplate.replace('{id}', encodeURIComponent(categoryID))}?scope=${scope}`;
        const response = await GET(url, {headers: {Accept: 'application/json'}});
        if (!response.ok) throw new Error(`属性加载失败（HTTP ${response.status}）`);
        const attributes: unknown = await response.json();
        if (!Array.isArray(attributes)) throw new Error('属性接口返回的数据格式不正确');
        return {container, scope, attributes: attributes as ProductAttribute[]};
      }));
      // Ignore stale responses when the category changes during a request.
      if (requestGeneration !== generation) return;
      for (const {container, scope, attributes} of loaded) renderAttributes(container, attributes, scope);
      setSubmitEnabled(true);
    } catch (error) {
      if (requestGeneration !== generation) return;
      for (const container of containers) {
        renderMessage(container, error instanceof Error ? error.message : '加载属性失败', 'error');
        const retry = document.createElement('button');
        retry.type = 'button';
        retry.className = 'ui small button';
        retry.textContent = '重新加载属性';
        retry.addEventListener('click', () => { void loadAttributes(); });
        container.appendChild(retry);
      }
    }
  };

  categorySelect.addEventListener('change', () => { void loadAttributes(); });
}
