import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'

function setAttribute(this: HTMLElement, name: string, value: string) {
  if (name === 'style') this.style.cssText = value
  else Element.prototype.setAttribute.call(this, name, value)
}

/**
 * xterm writes style elements and style attributes as text, and the security policy of MyVM
 * refuses both. This is the document with one difference: what it creates passes styles on
 * through the objects of the browser, which the policy allows.
 */
function styled() {
  const sheets: CSSStyleSheet[] = []
  const plain = (tag: string) => Document.prototype.createElement.call(document, tag)
  const create = (tag: string) => {
    if (tag !== 'style') return Object.assign(plain(tag), { setAttribute })
    const sheet = new CSSStyleSheet()
    sheets.push(sheet)
    document.adoptedStyleSheets.push(sheet)
    return Object.defineProperty(plain('template'), 'textContent', { set: (text: string) => sheet.replaceSync(text) })
  }
  const like = new Proxy(document, {
    get(real, name) {
      if (name === 'createElement') return create
      const v = Reflect.get(real, name, real)
      return typeof v === 'function' ? v.bind(real) : v
    },
  })
  /** The scroll bar of xterm 6.0 uses the real document in any case, but only while it opens. */
  const during = (open: () => void) => {
    document.createElement = create as typeof document.createElement
    try {
      open()
    } finally {
      Reflect.deleteProperty(document, 'createElement')
    }
  }
  const remove = () => {
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter((s) => !sheets.includes(s))
  }
  return { like, during, remove }
}

const text = new TextEncoder()

/** A terminal in el that always fills it. */
export async function openScreen(el: HTMLElement, on: { typed(bytes: Uint8Array<ArrayBuffer>): void; size(cols: number, rows: number): void }) {
  const css = getComputedStyle(el)
  const color = (name: string) => css.getPropertyValue(name).trim()
  const size = parseFloat(css.fontSize)
  // The width of a letter is measured once, so the font has to be there first.
  await document.fonts.load(`${size}px ${css.fontFamily}`).catch(() => {})
  const { like, during, remove } = styled()
  const term = new Terminal({
    documentOverride: like, fontFamily: css.fontFamily, fontSize: size, lineHeight: 1.2, cursorBlink: true, scrollback: 5000,
    theme: {
      background: color('--log'), foreground: color('--log-ink'), cursor: color('--brass'), cursorAccent: color('--log'),
      selectionBackground: color('--brass'), selectionForeground: color('--on-brass'),
    },
  })
  const fit = new FitAddon()
  term.loadAddon(fit)
  during(() => term.open(el))
  fit.fit()

  let ctrl = false
  const listeners = new Set<(on: boolean) => void>()
  const setCtrl = (next: boolean) => {
    ctrl = next
    listeners.forEach((l) => l(next))
  }
  const send = (s: string) => on.typed(text.encode(s))
  term.onData((s) => {
    if (!ctrl) return send(s)
    setCtrl(false)
    const c = s.toUpperCase().charCodeAt(0)
    send(s.length === 1 && c >= 64 && c < 96 ? String.fromCharCode(c - 64) : s)
  })
  term.onBinary((s) => on.typed(Uint8Array.from(s, (c) => c.charCodeAt(0))))
  term.onResize(({ cols, rows }) => on.size(cols, rows))
  // The same as in other terminals on Windows: Ctrl+C copies when something is selected, and
  // Ctrl+V pastes. The browser does both by itself when xterm leaves the key alone.
  term.attachCustomKeyEventHandler((e) => {
    if (!e.ctrlKey || e.altKey || e.metaKey || e.shiftKey) return true
    return !(e.code === 'KeyV' || (e.code === 'KeyC' && term.hasSelection()))
  })
  const watcher = new ResizeObserver(() => fit.fit())
  watcher.observe(el)

  return {
    get cols() { return term.cols },
    get rows() { return term.rows },
    write: (b: Uint8Array | string, done?: () => void) => term.write(b, done),
    focus: () => term.focus(),
    /** No more typing. What is on the screen stays readable. */
    stop() {
      term.options.disableStdin = true
      term.options.cursorBlink = false
    },
    /** The keys that a phone does not have. */
    press(key: 'esc' | 'tab' | 'up' | 'down' | 'left' | 'right') {
      const arrows = { up: 'A', down: 'B', right: 'C', left: 'D' }
      if (key === 'esc') send('\x1b')
      else if (key === 'tab') send('\t')
      else send((term.modes.applicationCursorKeysMode ? '\x1bO' : '\x1b[') + arrows[key])
      term.focus()
    },
    ctrl() {
      setCtrl(!ctrl)
      term.focus()
    },
    onCtrl: (l: (on: boolean) => void) => listeners.add(l),
    paste: (s: string) => term.paste(s),
    close() {
      watcher.disconnect()
      term.dispose()
      remove()
    },
  }
}
export type Screen = Awaited<ReturnType<typeof openScreen>>
