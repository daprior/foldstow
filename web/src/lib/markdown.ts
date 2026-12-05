import { marked } from "marked";
import DOMPurify from "dompurify";

/**
 * Render untrusted markdown (file contents) to safe HTML.
 *
 * Markdown may contain raw HTML. Beyond stripping scripts, nothing in it may
 * restyle or cover the app: no <style>, no style/class/id attributes, no forms
 * or interactive elements. Only plain document structure survives.
 */
const ALLOWED_TAGS = [
  "a", "b", "blockquote", "br", "code", "del", "em", "h1", "h2", "h3", "h4", "h5", "h6",
  "hr", "i", "img", "kbd", "li", "ol", "p", "pre", "s", "strong", "sub", "sup",
  "table", "tbody", "td", "th", "thead", "tr", "ul",
];
const ALLOWED_ATTR = ["href", "src", "alt", "title", "align", "start", "colspan", "rowspan"];

let hooked = false;
function ensureHook() {
  if (hooked) return;
  hooked = true;
  DOMPurify.addHook("afterSanitizeAttributes", (node) => {
    if (node.tagName === "A") {
      node.setAttribute("target", "_blank");
      node.setAttribute("rel", "noopener noreferrer");
    }
    // Images may only point at data: URIs or nowhere; remote and same-origin
    // URLs could be used to track viewers or to burn share download counters.
    if (node.tagName === "IMG") {
      const src = node.getAttribute("src") ?? "";
      if (!src.startsWith("data:image/")) node.removeAttribute("src");
    }
  });
}

export function renderMarkdown(text: string): string {
  ensureHook();
  const html = marked.parse(text, { async: false }) as string;
  return DOMPurify.sanitize(html, {
    ALLOWED_TAGS,
    ALLOWED_ATTR,
    ALLOW_DATA_ATTR: false,
    ALLOWED_URI_REGEXP: /^(?:https?:|mailto:|#|data:image\/)/i,
  });
}
