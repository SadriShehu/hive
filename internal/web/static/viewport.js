const keyboardIsAtLeast = 120;
const zoomedFrom = 1.02;

export function fitOf({ height, offsetTop, scale, layoutHeight }) {
  if (scale > zoomedFrom) return { height: 0, top: 0, keyboard: false };
  return { height, top: Math.max(0, offsetTop), keyboard: layoutHeight - height >= keyboardIsAtLeast };
}

export function followTheViewport(root = document.documentElement, viewport = window.visualViewport) {
  if (!viewport) return;
  const fit = () => {
    const { height, top, keyboard } = fitOf({
      height: viewport.height, offsetTop: viewport.offsetTop, scale: viewport.scale, layoutHeight: window.innerHeight,
    });
    if (height) {
      root.style.setProperty('--viewport-height', height + 'px');
      root.style.setProperty('--viewport-top', top + 'px');
    } else {
      root.style.removeProperty('--viewport-height');
      root.style.removeProperty('--viewport-top');
    }
    root.classList.toggle('has-keyboard', keyboard);
  };
  viewport.addEventListener('resize', fit);
  viewport.addEventListener('scroll', fit);
  fit();
}
