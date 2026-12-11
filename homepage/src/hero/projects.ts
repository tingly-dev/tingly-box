// The Tingly Projects hero: a small scripted scene of what Projects does.
// The markup (per language, in projects/index.html) holds every element in its
// final, composed state, which is what shows without JS and under reduced
// motion. The script plays it as a story: elements with `data-from="n"` (and
// `data-until="m"`) show from scene n (until m); elements with
// `data-states="n:state n:state"` take the latest state at or before the
// scene; the caption takes the `<li data-at="n">` of the hidden caption list.
// It plays a few rounds, then rests on the last scene; a click replays it.

/** How long each scene lasts, in ms: 0 empty, 1 the goal is typed, 2 the coordinator answers, 3 threads start,
 * 4 a thread asks, 5 the answer goes back, 6 the first PR lands, 7 everything is done. */
const SCENES = [700, 2200, 1300, 3000, 3000, 1300, 2800, 3200];
const ROUNDS = 3;

const reducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches;

/** The state `spec` ("3:working 6:ready") gives at `scene`, or undefined before its first. */
export function stateAt(spec: string, scene: number): string | undefined {
  let out: string | undefined;
  for (const part of spec.trim().split(/\s+/)) {
    const [at, state] = part.split(':');
    if (Number(at) <= scene) out = state;
  }
  return out;
}

/** Whether an element with `from` / `until` shows at `scene`. */
export function shownAt(from: number, until: number | undefined, scene: number): boolean {
  return scene >= from && (until === undefined || scene < until);
}

export function startProjectsStage(stage: HTMLElement, caption: HTMLElement | null, captions: HTMLElement | null): void {
  if (reducedMotion()) return;
  const timed = [...stage.querySelectorAll<HTMLElement>('[data-from]')];
  const stateful = [...stage.querySelectorAll<HTMLElement>('[data-states]')];
  const typed = [...stage.querySelectorAll<HTMLElement>('[data-type]')].map((el) => ({ el, text: el.textContent ?? '' }));
  const lines = [...(captions?.querySelectorAll<HTMLElement>('li[data-at]') ?? [])];

  let scene = 0;
  let round = 0;
  let timer = 0;
  let typing = 0;
  let visible = true;
  let resting = false;

  const show = (n: number): void => {
    scene = n;
    stage.dataset.scene = String(n);
    for (const el of timed) {
      const until = el.dataset.until === undefined ? undefined : Number(el.dataset.until);
      el.classList.toggle('on', shownAt(Number(el.dataset.from), until, n));
    }
    for (const el of stateful) {
      const s = stateAt(el.dataset.states ?? '', n);
      if (s) el.dataset.state = s;
    }
    const line = lines.filter((li) => Number(li.dataset.at) <= n).pop();
    if (caption && line) caption.textContent = line.textContent;
    // The goal types itself in scene 1.
    window.clearInterval(typing);
    for (const t of typed) {
      if (n !== 1) {
        t.el.textContent = n < 1 ? '' : t.text;
        continue;
      }
      let i = 0;
      t.el.textContent = '';
      const chars = [...t.text];
      typing = window.setInterval(() => {
        i += 1;
        t.el.textContent = chars.slice(0, i).join('');
        if (i >= chars.length) window.clearInterval(typing);
      }, Math.max(18, (SCENES[1] - 400) / chars.length));
    }
  };

  const next = (): void => {
    if (!visible) return;
    if (scene === SCENES.length - 1) {
      round += 1;
      if (round >= ROUNDS) {
        resting = true;
        stage.classList.add('is-idle');
        caption?.closest('.hero-level')?.classList.add('is-idle');
        return;
      }
      show(0);
    } else {
      show(scene + 1);
    }
    timer = window.setTimeout(next, SCENES[scene]);
  };

  const play = (): void => {
    window.clearTimeout(timer);
    resting = false;
    stage.classList.remove('is-idle');
    caption?.closest('.hero-level')?.classList.remove('is-idle');
    show(0);
    timer = window.setTimeout(next, SCENES[0]);
  };

  stage.classList.add('is-playing');
  // Off screen or in a background tab: hold where it is, go on when back.
  const resume = (): void => {
    if (resting) return;
    window.clearTimeout(timer);
    timer = window.setTimeout(next, SCENES[scene]);
  };
  new IntersectionObserver(([e]) => {
    visible = e.isIntersecting && document.visibilityState === 'visible';
    if (visible) resume();
  }).observe(stage);
  document.addEventListener('visibilitychange', () => {
    visible = document.visibilityState === 'visible';
    if (visible) resume();
  });
  stage.addEventListener('click', () => {
    if (resting) {
      round = 0;
      play();
    }
  });
  play();
}
