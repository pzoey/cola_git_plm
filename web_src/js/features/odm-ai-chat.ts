import type {DeepChat} from 'deep-chat';

type ChatMount = {
  host: HTMLElement;
  fallback: HTMLElement;
  intro: string;
  placeholder: string;
  ready?: () => void;
  send: (message: string) => Promise<string>;
};

const mounting = new WeakMap<HTMLElement, Promise<DeepChat>>();

function noMarkup(text: string) {
  // The component renders Markdown by default. Do not turn model output into
  // active markup, links or external images.
  return text.replaceAll('\\', '\\\\').replaceAll('[', '\\[').replaceAll('<', '&lt;');
}

async function mountChat({host, fallback, intro, placeholder, ready, send}: ChatMount) {
  await import('deep-chat');
  const chat = document.createElement('deep-chat') as DeepChat;
  chat.chatStyle = {
    width: '100%',
    height: '100%',
    boxSizing: 'border-box',
    colorScheme: 'inherit',
    backgroundColor: 'var(--color-body)',
    color: 'var(--color-text)',
    border: '0',
    borderRadius: '0',
  };
  chat.inputAreaStyle = {backgroundColor: 'var(--color-body)'};
  chat.textInput = {
    characterLimit: 2000,
    placeholder: {text: placeholder, style: {color: 'var(--color-text-light)'}},
    styles: {
      text: {color: 'var(--color-text)'},
      container: {backgroundColor: 'var(--color-box-body, var(--color-body))', borderColor: 'var(--color-secondary)', borderRadius: '12px', width: '96%', boxShadow: 'none'},
    },
  };
  chat.introMessage = {text: intro};
  chat.auxiliaryStyle = '* { scrollbar-width: thin; scrollbar-color: var(--color-secondary-dark-2, var(--color-secondary)) transparent; } ::-webkit-scrollbar { width: 7px; } ::-webkit-scrollbar-thumb { background: var(--color-secondary-dark-2, var(--color-secondary)); border-radius: 12px; } ::-webkit-scrollbar-track { background: transparent; }';
  chat.messageStyles = {
    default: {
      shared: {bubble: {color: 'var(--color-text)', overflowWrap: 'anywhere'}},
      user: {bubble: {backgroundColor: 'var(--color-primary-alpha-20, var(--color-secondary-alpha-20))'}},
      ai: {bubble: {backgroundColor: 'var(--color-secondary-alpha-20, var(--color-box-body))'}},
    },
  };
  chat.remarkable = {html: false, breaks: true};
  chat.errorMessages = {displayServiceErrorMessages: true};
  chat.requestBodyLimits = {maxMessages: 1};
  chat.connect = {
    handler: (body: {messages?: {role?: string; text?: string}[]}, signals) => {
      const message = body.messages?.at(-1)?.text ?? '';
      void send(message).then(
        (text) => signals.onResponse({text: noMarkup(text)}),
        (error: unknown) => signals.onResponse({error: error instanceof Error ? noMarkup(error.message) : '请求未完成，请重试。'}),
      ).catch(() => {});
    },
  };

  host.append(chat);
  host.hidden = false;
  fallback.hidden = true;
  ready?.();
  return chat;
}

export function initODMAIChat() {
  document.addEventListener('colaflow:open-ai-chat', (event) => {
    const config = (event as CustomEvent<ChatMount>).detail;
    if (!config?.host || !config.fallback || typeof config.send !== 'function') return;
    if (mounting.has(config.host)) return;
    const load = mountChat(config);
    mounting.set(config.host, load);
    void load.catch(() => {
      mounting.delete(config.host);
      config.host.replaceChildren();
      config.host.hidden = true;
      config.fallback.hidden = false;
    });
  });
}
