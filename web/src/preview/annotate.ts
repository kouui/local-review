// The annotation script of the HTML preview. The preview server puts it at the start of each page
// it serves (internal/preview), with the UI's origins in data-local-review-origins. It removes its
// own tag, so the page's elements are where the source has them, and does nothing until the
// review UI that frames the page sends it a state (see protocol.ts):
//
//   - marks: the comments on the page, drawn as boxes over their element or text, with a badge
//     (an element found by the server's rule, see locate.ts; one the page lacks gets no mark);
//   - element mode: the element under the mouse is outlined, and a click picks it;
//   - text mode: selecting text shows a button that picks it.
//
// Everything it draws lives in a shadow root on <html>, outside <body> and the page's styles.
import { FINGERPRINT_LEN, SPACES, locateElement } from './locate';
import type { FromPage, Mark, PageText, Pick, PickMode, ToPage } from './protocol';

type Body<T> = T extends unknown ? Omit<T, 'lr'> : never;

(() => {
  const me = document.currentScript as HTMLScriptElement | null;
  let origins: string[] = [];
  try {
    origins = JSON.parse(me?.dataset.localReviewOrigins ?? '[]');
  } catch {
    // No origins: nobody to talk to.
  }
  me?.remove();
  if (window.parent === window || !origins.length) return;

  /** The UI's origin, once it has spoken. */
  let ui: string | null = null;
  let mode: PickMode = 'browse';
  let marks: Mark[] = [];
  let label = 'Comment';
  let hovered: Element | null = null;
  let picked: Element | null = null;
  /** Text selected in text mode, waiting for its button (or picked with it). */
  let chosen: { range: Range; text: PageText; picked: boolean } | null = null;

  const post = (msg: Body<FromPage>) => {
    if (ui) window.parent.postMessage({ lr: 1, ...msg }, ui);
  };

  // The page's text, as the server reads it (anchor.parsePage): the text nodes outside elements
  // that don't show their text.
  const UNSHOWN = new Set(['script', 'style', 'noscript', 'template', 'title', 'textarea', 'xmp', 'iframe', 'noembed', 'noframes']);
  let layerHost: HTMLElement | null = null;

  function textNodes(): { nodes: Text[]; starts: number[]; text: string } {
    const nodes: Text[] = [];
    const starts: number[] = [];
    let text = '';
    const walker = document.createTreeWalker(document.documentElement, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT, {
      acceptNode: (n) => n.nodeType === Node.ELEMENT_NODE && (UNSHOWN.has((n as Element).localName) || n === layerHost)
        ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
    });
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      if (n.nodeType !== Node.TEXT_NODE) continue;
      nodes.push(n as Text);
      starts.push(text.length);
      text += (n as Text).data;
    }
    return { nodes, starts, text };
  }

  /** The offset in the page's text of a boundary point (a selection's start or end). */
  function offsetOf(idx: ReturnType<typeof textNodes>, node: Node, offset: number): number {
    const k = idx.nodes.indexOf(node as Text);
    if (k >= 0) return idx.starts[k] + offset;
    const at = document.createRange();
    at.setStart(node, offset);
    for (let i = 0; i < idx.nodes.length; i++) if (at.comparePoint(idx.nodes[i], 0) >= 0) return idx.starts[i];
    return idx.text.length;
  }

  /** The node and offset of a position in the page's text. */
  function pointAt(idx: ReturnType<typeof textNodes>, pos: number, end: boolean): [Text, number] {
    let lo = 0, hi = idx.nodes.length - 1;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (idx.starts[mid] < pos || (!end && idx.starts[mid] === pos)) lo = mid;
      else hi = mid - 1;
    }
    return [idx.nodes[lo], pos - idx.starts[lo]];
  }

  const commonSuffix = (a: string, b: string) => {
    let n = 0;
    while (n < a.length && n < b.length && a[a.length - 1 - n] === b[b.length - 1 - n]) n++;
    return n;
  };
  const commonPrefix = (a: string, b: string) => {
    let n = 0;
    while (n < a.length && n < b.length && a[n] === b[n]) n++;
    return n;
  };

  /** How many code points a string has (the server counts positions in code points). */
  const codePoints = (s: string) => {
    let n = 0;
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      if (c < 0xdc00 || c > 0xdfff) n++;
    }
    return n;
  };

  /**
   * The range of a piece of the page's text: the occurrence whose surroundings agree best, and of
   * those the one nearest its position (as the server's anchor.FindQuote chooses).
   */
  function findText(q: PageText): Range | null {
    if (!q.exact) return null;
    const idx = textNodes();
    let best = -1, bestScore = -1, bestDist = 0;
    let seen = 0, seenAt = 0; // code points before seenAt, counted as the search goes
    for (let at = idx.text.indexOf(q.exact); at >= 0; at = idx.text.indexOf(q.exact, at + 1)) {
      seen += codePoints(idx.text.slice(seenAt, at));
      seenAt = at;
      const score = commonSuffix(idx.text.slice(0, at), q.prefix) + commonPrefix(idx.text.slice(at + q.exact.length), q.suffix);
      const dist = Math.abs(seen - (q.position ?? 0));
      if (score > bestScore || (score === bestScore && dist < bestDist)) [best, bestScore, bestDist] = [at, score, dist];
    }
    if (best < 0) return null;
    const r = document.createRange();
    r.setStart(...pointAt(idx, best, false));
    r.setEnd(...pointAt(idx, best + q.exact.length, true));
    return r;
  }

  /** Text selected on the page, with a little of what is around it; null for a blank selection. */
  function selected(): { range: Range; text: PageText } | null {
    const sel = getSelection();
    if (!sel || sel.isCollapsed || !sel.rangeCount) return null;
    const r = sel.getRangeAt(0);
    const idx = textNodes();
    let from = offsetOf(idx, r.startContainer, r.startOffset);
    let to = offsetOf(idx, r.endContainer, r.endOffset);
    while (from < to && /\s/.test(idx.text[from])) from++;
    while (to > from && /\s/.test(idx.text[to - 1])) to--;
    if (from >= to) return null;
    const range = document.createRange();
    range.setStart(...pointAt(idx, from, false));
    range.setEnd(...pointAt(idx, to, true));
    return {
      range,
      text: {
        exact: idx.text.slice(from, to), prefix: idx.text.slice(Math.max(0, from - 32), from), suffix: idx.text.slice(to, to + 32),
        position: codePoints(idx.text.slice(0, from)),
      },
    };
  }

  // CSS paths, made the way the server makes them (anchor.cssPath): the element's #id when that is
  // unique in the page, else its tag, told from same-tag siblings by a class only it has or else
  // by :nth-of-type; a tag that isn't a CSS identifier (a:b) is * and its :nth-child.
  const PLAIN = /^-?[A-Za-z_][A-Za-z0-9_-]*$/;
  const PLAIN_TAG = /^[A-Za-z][A-Za-z0-9_-]*$/;
  function cssPath(el: Element): string {
    const parts: string[] = [];
    for (let n: Element | null = el; n && n !== document.documentElement; n = n.parentElement) {
      if (n.id && PLAIN.test(n.id) && document.querySelectorAll(`[id="${n.id}"]`).length === 1) {
        parts.push(`#${n.id}`);
        break;
      }
      let step = n.localName;
      const parent = n.parentElement;
      if (!PLAIN_TAG.test(step)) {
        step = '*';
        if (parent) step += `:nth-child(${[...parent.children].indexOf(n) + 1})`;
      } else if (parent) {
        const sibs = [...parent.children].filter((c) => c.localName === n!.localName);
        if (sibs.length > 1) {
          const cls = [...n.classList].find((c) => PLAIN.test(c) && !sibs.some((s) => s !== n && s.classList.contains(c)));
          step += cls ? `.${cls}` : `:nth-of-type(${sibs.indexOf(n) + 1})`;
        }
      }
      parts.push(step);
    }
    return parts.length ? parts.reverse().join(' > ') : 'html';
  }

  function query(css: string): Element | null {
    try {
      return document.querySelector(css);
    } catch {
      return null;
    }
  }

  // An element's text, as the server's fingerprint has it (anchor.fingerprint): its text nodes put
  // together, leaving out what the page doesn't show, then each run of whitespace as one space and
  // none at either end, cut to its first 80 code points with nothing added. Without text, its
  // first descriptive attribute, read the same way. Whitespace is Go's unicode.IsSpace (SPACES).
  // The server finds the picked element in the source by this text, and the marks are drawn on
  // the elements found by it, so the two must agree.
  const DESCRIBED_BY = ['alt', 'title', 'aria-label', 'src', 'href', 'placeholder', 'value', 'name'];
  const words = (s: string) => s.split(SPACES).filter(Boolean).join(' ');
  const cut = (s: string) => Array.from(s).slice(0, FINGERPRINT_LEN).join('');
  const fingerprint = (el: Element) => {
    let raw = '';
    const walk = (n: Node) => {
      for (const c of n.childNodes) {
        if (c.nodeType === Node.TEXT_NODE) raw += (c as Text).data;
        else if (c instanceof Element && !UNSHOWN.has(c.localName) && c !== layerHost) walk(c);
      }
    };
    walk(el);
    const text = words(raw);
    if (text) return cut(text);
    for (const k of DESCRIBED_BY) {
      const v = words(el.getAttribute(k) ?? '');
      if (v) return cut(v);
    }
    return '';
  };

  function pickElement(el: Element) {
    picked = el;
    chosen = null;
    const pick: Pick = { kind: 'element', css: cssPath(el), tag: el.localName, text: fingerprint(el) };
    post({ type: 'pick', pick });
    draw();
  }

  // The layer everything is drawn on.
  let layer: HTMLElement | null = null;
  function ensureLayer(): HTMLElement {
    if (layer && layerHost?.isConnected) return layer;
    layerHost = document.createElement('local-review-layer');
    layerHost.setAttribute('style', 'all: initial !important; position: absolute !important; left: 0 !important; top: 0 !important; '
      + 'width: 0 !important; height: 0 !important; z-index: 2147483647 !important; display: block !important; overflow: visible !important;');
    const root = layerHost.attachShadow({ mode: 'open' });
    root.innerHTML = `<style>
      section { ${__BADGE_VARS__} }
      div { position: absolute; box-sizing: border-box; pointer-events: none; border-radius: 3px; }
      .mark { border: 2px solid #d4a72c; background: rgba(212, 167, 44, .12); }
      .mark.draft { border-color: #8250df; background: rgba(130, 80, 223, .10); }
      .mark.text { border-width: 0 0 2px; background: rgba(212, 167, 44, .30); border-radius: 0; }
      .mark.text.draft { background: rgba(130, 80, 223, .22); }
      .hover { border: 2px dashed #0969da; background: rgba(9, 105, 218, .06); }
      .picked { border: 2px solid #0969da; background: rgba(9, 105, 218, .14); }
      .picked.text { border-width: 0; background: rgba(9, 105, 218, .25); border-radius: 0; }
      .flash { animation: flash .5s ease-in-out 3; }
      @keyframes flash { 50% { background: rgba(255, 140, 0, .55); border-color: #ff8c00; } }
      button { position: absolute; pointer-events: auto; font: 500 12px/1 system-ui, sans-serif; padding: 6px 10px;
               border-radius: 6px; border: none; background: #0969da; color: #fff; cursor: pointer;
               box-shadow: 0 2px 6px rgba(0, 0, 0, .3); }
      button.badge { min-width: 20px; height: 20px; padding: 0 5px; border-radius: 10px;
               background: var(--badge-bg); color: var(--badge-fg);
               font: 600 11px/20px system-ui, sans-serif; text-align: center; transform: translate(-60%, -60%);
               box-shadow: 0 1px 3px rgba(0, 0, 0, .3); }
      button.badge.draft { background: var(--badge-draft-bg); color: var(--badge-draft-fg); }
      button:focus-visible { outline: 2px solid #0969da; outline-offset: 2px; }
    </style><section></section>`;
    document.documentElement.appendChild(layerHost);
    layer = root.querySelector('section')!;
    return layer;
  }

  function box(cls: string, r: DOMRect, attrs: Record<string, string> = {}): HTMLElement {
    const d = document.createElement('div');
    d.className = cls;
    d.style.left = `${r.left + scrollX}px`;
    d.style.top = `${r.top + scrollY}px`;
    d.style.width = `${r.width}px`;
    d.style.height = `${r.height}px`;
    for (const [k, v] of Object.entries(attrs)) d.setAttribute(k, v);
    layer!.appendChild(d);
    return d;
  }

  /**
   * The elements of the element marks, found by the server's rule (locate.ts): by tag and text,
   * the path telling apart elements alike, so that a mark is on its element also when the page's
   * scripts put elements before it. null for one the page doesn't have. Kept until the page or
   * the marks change: a scroll draws again without looking again.
   */
  const located = new Map<Mark, Element | null>();
  function elementOf(m: Mark): Element | null {
    if (!m.element) return null;
    let el = located.get(m);
    if (el === undefined || (el && !el.isConnected)) {
      const all = () => [...document.querySelectorAll('*')].filter((e) => e !== layerHost);
      el = locateElement(m.element, query(m.element.css), all, { tag: (e) => e.localName, text: fingerprint, path: cssPath });
      located.set(m, el);
    }
    return el;
  }

  function rectsOf(m: Mark): DOMRect[] {
    if (m.element) {
      const el = elementOf(m);
      return el ? [el.getBoundingClientRect()] : [];
    }
    const r = m.text ? findText(m.text) : null;
    return r ? [...r.getClientRects()].filter((x) => x.width && x.height) : [];
  }

  /** Draws the marks, the pick and the hovered element; returns the marks not on the page. */
  function draw(): string[] {
    const l = ensureLayer();
    // The badges are drawn anew: the one the keyboard is on keeps the focus.
    const focused = ((l.getRootNode() as ShadowRoot).activeElement as HTMLElement | null)?.dataset.badge;
    l.replaceChildren();
    const missing: string[] = [];
    for (const m of marks) {
      const rects = rectsOf(m);
      if (!rects.length) {
        missing.push(m.id);
        continue;
      }
      const cls = `mark${m.element ? '' : ' text'}${m.draft ? ' draft' : ''}${flashing?.id === m.id ? ' flash' : ''}`;
      for (const r of rects) {
        const d = box(cls, r, { 'data-mark': m.id });
        // A flash goes on from where it was: the boxes are new, the animation isn't.
        if (flashing?.id === m.id) d.style.animationDelay = `${flashing.at - performance.now()}ms`;
      }
      // A native button: it takes the keyboard's focus, Enter and Space, and has a name.
      const b = document.createElement('button');
      b.className = `badge${m.draft ? ' draft' : ''}`;
      b.dataset.badge = m.id;
      b.textContent = String(m.n);
      b.setAttribute('aria-label', m.label);
      b.title = m.label;
      b.style.left = `${rects[0].right + scrollX}px`;
      b.style.top = `${rects[0].top + scrollY}px`;
      l.appendChild(b);
      if (m.id === focused) b.focus({ preventScroll: true });
      b.addEventListener('click', (e) => {
        e.preventDefault();
        e.stopPropagation();
        post({ type: 'open', id: m.id });
      });
    }
    if (picked?.isConnected) box('picked', picked.getBoundingClientRect(), { 'data-picked': '' });
    if (chosen) {
      for (const r of chosen.range.getClientRects()) if (r.width && r.height) box('picked text', r, { 'data-picked': '' });
      if (!chosen.picked) {
        const rects = [...chosen.range.getClientRects()];
        const last = rects[rects.length - 1];
        if (last) {
          const btn = document.createElement('button');
          btn.textContent = label;
          btn.dataset.comment = '';
          btn.style.left = `${last.right + scrollX + 4}px`;
          btn.style.top = `${last.bottom + scrollY + 4}px`;
          btn.addEventListener('mousedown', (e) => e.preventDefault());
          btn.addEventListener('click', (e) => {
            e.preventDefault();
            e.stopPropagation();
            if (!chosen) return;
            chosen.picked = true;
            post({ type: 'pick', pick: { kind: 'text', ...chosen.text } });
            getSelection()?.removeAllRanges();
            draw();
          });
          l.appendChild(btn);
        }
      }
    }
    if (mode === 'element' && hovered && hovered !== picked && hovered.isConnected) box('hover', hovered.getBoundingClientRect());
    return missing;
  }

  /** The marks not on the page, as the UI was last told. */
  let told = '[]';

  let queued = false;
  function redraw() {
    if (queued || !ui) return;
    queued = true;
    requestAnimationFrame(() => {
      queued = false;
      const missing = draw();
      // The page changed which of them it has (a script added or removed their elements).
      if (JSON.stringify(missing) !== told) {
        told = JSON.stringify(missing);
        post({ type: 'missing', missing });
      }
    });
  }

  /** The mark flashing, and since when; draw keeps it flashing. */
  let flashing: { id: string; at: number } | null = null;
  function flash(id: string) {
    const m = marks.find((x) => x.id === id);
    if (!m) return;
    const r = m.element ? elementOf(m) : m.text ? findText(m.text) : null;
    if (!r) return;
    const rect = r.getBoundingClientRect();
    scrollTo({ top: rect.top + scrollY - innerHeight / 3, left: 0, behavior: 'instant' });
    const now = { id, at: performance.now() };
    flashing = now;
    draw();
    setTimeout(() => {
      if (flashing !== now) return;
      flashing = null;
      for (const d of layer?.querySelectorAll(`[data-mark="${CSS.escape(id)}"]`) ?? []) d.classList.remove('flash');
    }, 1600);
  }

  const inLayer = (e: Event) => !!layerHost && e.composedPath().includes(layerHost);

  window.addEventListener('message', (e: MessageEvent) => {
    if (e.source !== window.parent || !origins.includes(e.origin)) return;
    const m = e.data as ToPage;
    if (!m || m.lr !== 1) return;
    ui = e.origin;
    switch (m.type) {
      case 'state': {
        if (m.mode !== mode) {
          hovered = null;
          if (m.mode !== 'text' && chosen && !chosen.picked) chosen = null;
        }
        mode = m.mode;
        marks = m.marks;
        label = m.label;
        located.clear();
        const missing = draw();
        told = JSON.stringify(missing);
        post({ type: 'page', path: location.pathname, missing });
        break;
      }
      case 'focus':
        flash(m.id);
        break;
      case 'step': {
        if (!picked) break;
        const next = m.dir === 'parent'
          ? (picked.parentElement !== document.documentElement ? picked.parentElement : null)
          : [...picked.children].find((c) => c !== layerHost) ?? null;
        if (next) pickElement(next);
        break;
      }
      case 'unpick':
        picked = null;
        chosen = null;
        draw();
        break;
    }
  });

  // Element mode: the page doesn't get the clicks (links don't navigate, buttons don't submit).
  for (const type of ['mousedown', 'mouseup', 'click', 'dblclick', 'auxclick'] as const) {
    window.addEventListener(type, (e) => {
      if (mode !== 'element' || !ui || inLayer(e) || !(e.target instanceof Element)) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      if (type === 'click') pickElement(e.target);
    }, true);
  }
  window.addEventListener('mousemove', (e) => {
    if (mode !== 'element' || !ui || inLayer(e)) return;
    const t = e.target instanceof Element ? e.target : null;
    if (t !== hovered) {
      hovered = t;
      redraw();
    }
  }, true);
  // Text mode: a selection gets a button to comment on it once it is made: when the mouse button
  // goes up, or when the selection has stopped changing for a moment (the keyboard selects without
  // a mouseup). While the mouse drags, the selection changes all the time: mouseup takes it then.
  // A selection taken twice (by both) is drawn once, so the button stays where it is.
  let dragging = false;
  let settling: ReturnType<typeof setTimeout> | undefined;
  function takeSelection() {
    clearTimeout(settling);
    if (mode !== 'text' || !ui) return;
    const s = selected();
    if (s) {
      if (chosen && !chosen.picked && chosen.text.exact === s.text.exact && chosen.text.position === s.text.position) return;
      chosen = { ...s, picked: false };
    } else if (chosen && !chosen.picked) chosen = null;
    else return;
    draw();
  }
  document.addEventListener('mousedown', (e) => {
    if (mode === 'text' && !inLayer(e)) dragging = true;
  });
  // A drag let go of outside the frame has no mouseup here; the next move without a button ends it.
  document.addEventListener('mousemove', (e) => {
    if (dragging && !e.buttons) dragging = false;
  });
  document.addEventListener('mouseup', (e) => {
    dragging = false;
    if (mode !== 'text' || !ui || inLayer(e)) return;
    setTimeout(takeSelection);
  });
  document.addEventListener('selectionchange', () => {
    if (mode !== 'text' || !ui || dragging) return;
    clearTimeout(settling);
    settling = setTimeout(takeSelection, 150);
  });
  // A link to another file of the same tree and revision: the UI opens that file, whatever kind of
  // file it is (only an HTML page would tell the UI where the frame went), so the frame stays.
  // Clicks the page handled itself, and ones meant for another tab or a download, are left alone.
  window.addEventListener('click', (e) => {
    if (!ui || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || inLayer(e)) return;
    const a = e.target instanceof Element ? e.target.closest('a[href], area[href]') : null;
    const target = a?.getAttribute('target');
    if (!a || (target && target !== '_self') || a.hasAttribute('download')) return;
    let url: URL;
    try {
      url = new URL(a.getAttribute('href')!, document.baseURI);
    } catch {
      return;
    }
    const root = location.pathname.split('/').slice(0, 4).join('/') + '/';
    if (url.origin !== location.origin || !url.pathname.startsWith(root) || url.pathname === location.pathname) return;
    e.preventDefault();
    post({ type: 'go', path: url.pathname });
  });
  addEventListener('resize', redraw);
  // A scroll moves what is in a scrolled box, and fixed and sticky things: draw again. Scroll
  // events don't bubble, but they pass the window on their way down.
  addEventListener('scroll', redraw, { capture: true, passive: true });
  addEventListener('load', redraw);
  addEventListener('DOMContentLoaded', () => {
    new ResizeObserver(redraw).observe(document.body);
    // The page changed: its elements are looked for again, as the marks are drawn again.
    new MutationObserver(() => {
      located.clear();
      redraw();
    }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true });
  });
})();
