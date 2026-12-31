/**
 * Moves a fixed overlay element to `document.body` so ancestor stacking contexts
 * (transforms, filters, backdrop-blur, opacity animations, overflow clipping)
 * can never trap modals, drawers, confirmations, toasts, or fixed popovers
 * beneath sticky headers or sidebars.
 */
export function portal(node: HTMLElement, target: HTMLElement | null = null) {
  if (typeof document === 'undefined') {
    return {};
  }
  let host: HTMLElement = target ?? document.body;
  host.appendChild(node);

  return {
    update(nextTarget: HTMLElement | null = null) {
      const nextHost = nextTarget ?? document.body;
      if (nextHost !== host) {
        host = nextHost;
        host.appendChild(node);
      }
    },
    destroy() {
      if (node.parentNode) {
        node.parentNode.removeChild(node);
      }
    },
  };
}
