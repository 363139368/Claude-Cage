// Measure layout dimensions so the opening scale animation cannot shift the menu.
export function placeMenu(element, { anchor, point, bounds }) {
  const edge = 8, gap = 4;
  const fit = (value, limit) => Math.max(edge, Math.min(value, limit - edge));
  const region = bounds?.getBoundingClientRect();
  if (region) {
    element.style.width = Math.min(region.width, window.innerWidth - 2 * edge) + "px";
    element.style.minWidth = "0";
  }
  const box = (region ? anchor.closest(".account-desktop-row") : anchor).getBoundingClientRect();
  const above = box.top - gap - edge;
  const below = window.innerHeight - box.bottom - gap - edge;
  element.style.maxHeight = (point ? window.innerHeight - 2 * edge : Math.max(above, below)) + "px";
  const width = element.offsetWidth, height = element.offsetHeight;
  const left = point?.x ?? region?.left ?? (box.right - width);
  const top = point?.y ?? (height <= below || below >= above ? box.bottom + gap : box.top - gap - height);
  element.style.left = fit(left, window.innerWidth - width) + "px";
  element.style.top = fit(top, window.innerHeight - height) + "px";
}
