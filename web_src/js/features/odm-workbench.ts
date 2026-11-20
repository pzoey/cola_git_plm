import {showElem, toggleElem} from '../utils/dom.ts';

// Enhance the server-rendered workbench without replacing its data or navigation.
export function initODMWorkbench(): void {
  const root = document.querySelector<HTMLElement>('[data-odm-workbench]');
  if (!root) return;

  const navigation = root.querySelector<HTMLElement>('#odm-workbench-navigation');
  const navigationToggle = root.querySelector<HTMLButtonElement>('[data-workbench-nav-toggle]');
  if (navigation && navigationToggle) {
    root.classList.add('is-enhanced');
    showElem(navigationToggle);
    navigationToggle.addEventListener('click', () => {
      const expanded = navigationToggle.getAttribute('aria-expanded') !== 'true';
      navigationToggle.setAttribute('aria-expanded', String(expanded));
      navigation.classList.toggle('is-open', expanded);
    });
    root.addEventListener('keydown', (event) => {
      if (event.key !== 'Escape' || navigationToggle.getAttribute('aria-expanded') !== 'true') return;
      navigationToggle.setAttribute('aria-expanded', 'false');
      navigation.classList.remove('is-open');
      navigationToggle.focus();
    });
  }

  const filters = root.querySelector<HTMLElement>('[data-workbench-filters]');
  const search = root.querySelector<HTMLInputElement>('[data-workbench-search]');
  const noResults = root.querySelector<HTMLElement>('[data-workbench-no-results]');
  const resultCount = root.querySelector<HTMLElement>('[data-workbench-result-count]');
  if (!filters || !search || !noResults || !resultCount) return;

  const tasks = Array.from(root.querySelectorAll<HTMLElement>('[data-workbench-task]'));
  const buttons = root.querySelectorAll<HTMLButtonElement>('[data-workbench-status]');
  let status = '';

  const applyFilters = () => {
    const query = search.value.trim().toLowerCase();
    let visible = 0;
    for (const task of tasks) {
      const matches = (!status || task.getAttribute('data-task-status') === status) &&
        (task.textContent || '').toLowerCase().includes(query);
      toggleElem(task, matches);
      if (matches) visible++;
    }
    toggleElem(noResults, visible === 0);
    resultCount.textContent = `本页显示 ${visible} / ${tasks.length} 项待办`;
    for (const button of buttons) {
      const active = button.getAttribute('data-workbench-status') === status;
      button.classList.toggle('is-active', active);
      button.setAttribute('aria-pressed', String(active));
    }
  };

  for (const button of buttons) {
    button.addEventListener('click', () => {
      status = button.getAttribute('data-workbench-status')!;
      applyFilters();
    });
  }
  search.addEventListener('input', applyFilters);
  root.querySelector<HTMLButtonElement>('[data-workbench-clear]')?.addEventListener('click', () => {
    search.value = '';
    status = '';
    applyFilters();
    search.focus();
  });
  showElem(filters);
  applyFilters();
}
