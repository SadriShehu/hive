import { test, equal } from './harness.js';
import { fitOf, followTheViewport } from '../viewport.js';

test('viewport: the keyboard is open when a large part of the page is covered', () => {
  equal(fitOf({ height: 844, offsetTop: 0, scale: 1, layoutHeight: 844 }), { height: 844, top: 0, keyboard: false });
  equal(fitOf({ height: 460, offsetTop: 120, scale: 1, layoutHeight: 844 }), { height: 460, top: 120, keyboard: true });
  equal(fitOf({ height: 780, offsetTop: 0, scale: 1, layoutHeight: 844 }).keyboard, false);
});

test('viewport: a pinch to zoom does not make the page smaller', () => {
  equal(fitOf({ height: 400, offsetTop: 90, scale: 2, layoutHeight: 844 }), { height: 0, top: 0, keyboard: false });
});

test('viewport: the page follows the keyboard, and takes its full height again', () => {
  const root = document.createElement('div');
  const viewport = Object.assign(new EventTarget(), { height: window.innerHeight - 300, offsetTop: 40, scale: 1 });
  followTheViewport(root, viewport);
  equal([root.style.getPropertyValue('--viewport-height'), root.style.getPropertyValue('--viewport-top'), root.className],
    [window.innerHeight - 300 + 'px', '40px', 'has-keyboard']);
  Object.assign(viewport, { height: window.innerHeight, offsetTop: 0 });
  viewport.dispatchEvent(new Event('resize'));
  equal([root.style.getPropertyValue('--viewport-height'), root.className], [window.innerHeight + 'px', '']);
  viewport.scale = 3;
  viewport.dispatchEvent(new Event('scroll'));
  equal(root.style.getPropertyValue('--viewport-height'), '');
});
