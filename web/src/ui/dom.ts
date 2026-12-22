/*
 * Shared DOM builder (naslo-3gf dedup): the one `el()` for the small
 * raw-DOM UI — create a typed element, apply attributes, optionally set
 * textContent. No virtual DOM and no patching: call sites own their
 * nodes and their listeners.
 */

/** Creates one element of exactly `tag`'s type, sets the given
 * attributes (verbatim strings), and optionally appends its text or one
 * child node (e.g. an inline SVG icon — no HTML string parsing). */
export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs: Record<string, string> = {},
  content?: string | Node,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  if (content !== undefined) {
    if (typeof content === "string") node.textContent = content;
    else node.append(content);
  }
  return node;
}
