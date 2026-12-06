import type {DeepChat} from 'deep-chat';

type ChatMount = {
  host: HTMLElement;
  fallback: HTMLFormElement;
  send: (message: string) => Promise<string>;
};

const mounting = new WeakMap<HTMLElement, Promise<DeepChat>>();

function noMarkup(text: string) {
  // The component renders Markdown by default. Do not turn model output into
  // active markup, links or external images.
  return text.replaceAll('\\', '\\\\').replaceAll('[', '\\[').replaceAll('<', '&lt;');
}

async function mountChat({host, fallback, send}: ChatMount) {
  await import('deep-chat');
  const chat = document.createElement('deep-chat') as DeepChat;
  chat.chatStyle = {
    width: '100%',
    height: 'min(22rem, 46dvh)',
    backgroundColor: 'var(--color-body)',
    color: 'var(--color-text)',
    border: '1px solid var(--color-secondary)',
    borderRadius: '8px',
  };
  chat.inputAreaStyle = {backgroundColor: 'var(--color-body)'};
  chat.textInput = {
    characterLimit: 2000,
    placeholder: {text: '描述这次发生了什么，或直接补充上一轮', style: {color: 'var(--color-text-light)'}},
    styles: {
      text: {color: 'var(--color-text)'},
      container: {backgroundColor: 'var(--color-box-body, var(--color-body))', borderColor: 'var(--color-secondary)'},
    },
  };
  chat.introMessage = {text: '我可以为当前线索拟写跟进记录。你可以直接告诉我这次沟通的结果。'};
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
