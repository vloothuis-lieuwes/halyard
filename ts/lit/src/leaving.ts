/**
 * Keeps an element the client just removed on view while its exit animation
 * runs, so a theme can animate a close (a closed overlay region or its second
 * page). The element gets the class hy-leaving, is inert and hidden from
 * assistive technology at once, and loses the attributes the client finds
 * screens and regions by. It goes when its animation ends, after the
 * animation's own time as a fallback, or at once when the theme gives it no
 * animation.
 */

/** Extra time past the animation before the fallback removes the element. */
const SLACK_MS = 100;

/** Seconds or milliseconds of a CSS time, as milliseconds. */
function ms(time: string): number {
  const n = parseFloat(time);
  if (!Number.isFinite(n)) return 0;
  return time.trim().endsWith("ms") ? n : n * 1000;
}

/** The longest delay plus duration of the element's animations, 0 when it has none. */
function animationMs(el: HTMLElement): number {
  const style = getComputedStyle(el);
  const names = (style.animationName || "none").split(",");
  const durations = (style.animationDuration || "0s").split(",");
  const delays = (style.animationDelay || "0s").split(",");
  let longest = 0;
  names.forEach((name, i) => {
    if (name.trim() === "none") return;
    const total = ms(durations[i % durations.length] ?? "0s") + ms(delays[i % delays.length] ?? "0s");
    longest = Math.max(longest, total);
  });
  return longest;
}

/**
 * Puts el back into parent before the node before, as a leaving element.
 * Returns a function that removes it at once; calling it again does nothing.
 */
export function leave(el: HTMLElement, parent: Node, before: Node | null): () => void {
  for (const x of [el, ...el.querySelectorAll<HTMLElement>("[data-hy-screen],[data-hy-region]")]) {
    x.removeAttribute("data-hy-screen");
    x.removeAttribute("data-hy-region");
  }
  el.classList.add("hy-leaving");
  el.inert = true;
  el.setAttribute("aria-hidden", "true");
  parent.insertBefore(el, before);
  let timer: ReturnType<typeof setTimeout> | null = null;
  const end = (e: Event): void => {
    if (e.target === el) done();
  };
  const done = (): void => {
    if (timer) clearTimeout(timer);
    timer = null;
    el.removeEventListener("animationend", end);
    el.removeEventListener("animationcancel", end);
    el.remove();
  };
  const time = animationMs(el);
  if (!time) {
    done();
    return done;
  }
  el.addEventListener("animationend", end);
  el.addEventListener("animationcancel", end);
  timer = setTimeout(done, time + SLACK_MS);
  return done;
}
