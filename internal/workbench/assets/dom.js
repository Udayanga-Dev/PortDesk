export const byId = (id) => document.getElementById(id);

export function node(tag, text, className) {
  const item = document.createElement(tag);
  if (text !== undefined) item.textContent = text;
  if (className) item.className = className;
  return item;
}

export function setError(element, message) {
  element.textContent = message;
  element.hidden = !message;
}
