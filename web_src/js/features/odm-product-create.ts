
export function initODMProductCreate(): void {
  const categorySelect = document.getElementById('product-category') as HTMLSelectElement | null;
  const container = document.getElementById('product-attributes');

  if (!categorySelect || !container) return;

  const renderMessage = (message: string, type = 'info') => {
    container.replaceChildren();

    const element = document.createElement('div');
    element.className = `ui ${type} message`;
    element.textContent = message;

    container.appendChild(element);
  };

  const loadAttributes = async (categoryID: string) => {
    if (!categoryID) {
      renderMessage('请选择产品分类，系统将自动加载对应的产品属性。');
      return;
    }

    renderMessage('正在加载产品属性...', 'info');

    try {
      const urlTemplate = categorySelect.dataset.attributesUrl;
      if (!urlTemplate) throw new Error('缺少属性查询接口地址');

      const url = urlTemplate.replace('{id}', encodeURIComponent(categoryID));
      const response = await fetch(url, {
        headers: {Accept: 'application/json'},
        credentials: 'same-origin',
      });

      if (!response.ok) {
        throw new Error(`属性加载失败（HTTP ${response.status}）`);
      }

      const attributes = await response.json();

      if (!Array.isArray(attributes)) {
        throw new Error('属性接口返回的数据格式不正确');
      }

      container.replaceChildren();

      if (attributes.length === 0) {
        renderMessage('当前分类暂无产品级属性。');
        return;
      }

      for (const attr of attributes) {
        if (!attr.visible) continue;

        const field = document.createElement('div');
        field.className = attr.required ? 'required field' : 'field';

        const label = document.createElement('label');
        label.textContent = attr.attribute_name + (attr.unit ? ` (${attr.unit})` : '');
        field.appendChild(label);

        let input: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;

        if (attr.data_type === 'textarea') {
          input = document.createElement('textarea');
          input.rows = 3;
        } else if (['select', 'multi_select'].includes(attr.data_type)) {
          input = document.createElement('select');

          if (attr.data_type === 'multi_select') {
            input.multiple = true;
          } else {
            input.add(new Option('请选择', ''));
          }

          for (const option of attr.options || []) {
            input.add(new Option(option.label, option.value));
          }
        } else if (attr.data_type === 'boolean') {
          input = document.createElement('select');
          input.add(new Option('请选择', ''));
          input.add(new Option('是', 'true'));
          input.add(new Option('否', 'false'));
        } else {
          input = document.createElement('input');

          const types: Record<string, string> = {
            number: 'number',
            date: 'date',
            datetime: 'datetime-local',
            url: 'url',
          };

          input.type = types[attr.data_type] || 'text';
        }

        input.name = `attributes[${attr.attribute_id}]`;
        input.required = Boolean(attr.required);
        input.disabled = !attr.editable;

        if (attr.default_value !== undefined && attr.default_value !== null) {
          input.value = String(attr.default_value);
        }

        field.appendChild(input);
        container.appendChild(field);
      }
    } catch (error) {
      renderMessage(
        error instanceof Error ? error.message : '加载产品属性失败',
        'error',
      );
    }
  };

  categorySelect.addEventListener('change', () => {
    void loadAttributes(categorySelect.value);
  });
}
