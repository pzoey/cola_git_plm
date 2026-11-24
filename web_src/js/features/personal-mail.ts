import {registerGlobalInitFunc} from '../modules/observer.ts';

export function initPersonalMail() {
  registerGlobalInitFunc('initPersonalMailSend', (form: HTMLFormElement) => {
    const button = form.querySelector<HTMLButtonElement>('button[type=submit]')!;
    let submitted = false;
    form.addEventListener('submit', (event) => {
      if (submitted) {
        event.preventDefault();
        return;
      }
      submitted = true;
      button.disabled = true;
      button.textContent = '发送中…';
      button.setAttribute('aria-busy', 'true');
    });
    // Restore controls when navigating back from a completed POST.
    window.addEventListener('pageshow', () => {
      submitted = false;
      button.disabled = false;
      button.textContent = '发送邮件';
      button.removeAttribute('aria-busy');
    });
  });
}
