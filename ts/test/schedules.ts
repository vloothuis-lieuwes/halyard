// Enumerate linear extensions of a small dependency graph. Each key occurs once.
export function orders<T extends string>(graph: Record<T, NoInfer<T>[]>): T[][] {
  const events = Object.keys(graph) as T[];
  function visit(done: T[]): T[][] {
    if (done.length === events.length) return [done];
    const ready = events.filter(e => !done.includes(e) && graph[e].every(d => done.includes(d)));
    if (!ready.length) throw new Error("cyclic schedule or missing prerequisite");
    return ready.flatMap(e => visit([...done, e]));
  }
  return visit([]);
}

// The caller decides which events are optional and which failure to preserve.
export async function reduceSchedule<T>(events: T[], optional: T[], reproduces: (candidate: T[]) => Promise<boolean>) {
  let best = events;
  for (const event of optional) {
    const candidate = best.filter(e => e !== event);
    if (candidate.length < best.length && await reproduces(candidate)) best = candidate;
  }
  return best;
}
