/*
 * Dashboard-local DOM builder (naslo-9fl). Deliberately a SELF-CONTAINED
 * copy of the tiny `el()` shape: this ticket's write-set excludes ui/**
 * (another stream owns it), so the dashboard imports nothing from there —
 * an 8-line pure helper is cheaper than a dependency on a file under
 * someone else's edit. Same contract: typed tag, verbatim attributes,
 * optional textContent.
 */
export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  attrs: Record<string, string> = {},
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  if (text !== undefined) node.textContent = text;
  return node;
}
