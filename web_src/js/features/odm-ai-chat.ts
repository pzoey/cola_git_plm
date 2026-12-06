import type {DeepChat} from 'deep-chat';

type ChatMount = {
  host: HTMLElement;
  fallback: HTMLElement;
  intro: string;
  history: {role: 'user' | 'ai'; text: string}[];
  unavailable?: (host: HTMLElement) => void;
};

const mounting = new WeakMap<HTMLElement, Promise<DeepChat | undefined>>();

function noMarkup(text: string) {
  // The component renders Markdown by default. Do not turn model output into
  // active markup, links or external images.
  return text.replaceAll('\\', '\\\\').replaceAll('[', '\\[').replaceAll('<', '&lt;');
}

async function mountChat({host, fallback, intro, history}: ChatMount) {
  await import('deep-chat');
  if (!host.isConnected) return;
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
  // Keep a shared composer outside the shadow root so drag/paste previews
  // and validation work before Deep Chat adds a message.
  // This instance only renders messages. A configured local handler suppresses
  // Deep Chat's default developer onboarding without calling a remote endpoint.
  chat.connect = {handler: (_body, signals) => {
    void signals.onResponse({error: '请使用下方的发送按钮。'});
  }};
  chat.inputAreaStyle = {display: 'none'};
  chat.textInput = {disabled: true};
  chat.history = history.map(({role, text}) => ({role, text: noMarkup(text)}));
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
  host.append(chat);
  host.hidden = false;
  fallback.hidden = true;
  return chat;
}

export function initODMAIChat() {
  document.addEventListener('colaflow:open-ai-chat', (event) => {
    const config = (event as CustomEvent<ChatMount>).detail;
    if (!config?.host || !config.fallback || !Array.isArray(config.history)) return;
    if (mounting.has(config.host)) return;
    const load = mountChat(config);
    mounting.set(config.host, load);
    void load.catch(() => {
      mounting.delete(config.host);
      if (!config.host.isConnected) return;
      config.host.replaceChildren();
      config.host.hidden = true;
      config.fallback.hidden = false;
      config.unavailable?.(config.host);
    });
  });
  document.addEventListener('colaflow:ai-transcript-message', (event) => {
    const {host, message} = (event as CustomEvent<{host: HTMLElement; message: ChatMount['history'][number]}>).detail;
    const chat = host?.querySelector('deep-chat') as DeepChat | null;
    if (chat) chat.addMessage({role: message.role, text: noMarkup(message.text)});
  });
}
