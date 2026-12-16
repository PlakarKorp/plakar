/** Finds the row of a restore point in the lists of the pages. */
export function rowSelector(id: string) {
  const mark = `[data-restore-point="${id}"]`;
  return `#main_scroll :is(tr:has(${mark}), a${mark})`;
}

/**
 * Lists the restore points a text names. Those of a table are left out, unless
 * it names a single one: every row of the page would stand out otherwise.
 */
export function namedRefs(
  container: Element,
  isInView: (link: Element) => boolean = () => true
): string[] {
  const ids = [...container.querySelectorAll<HTMLElement>("[data-ref]")]
    .filter((link) => {
      const table = link.closest("table");
      return (
        isInView(link) &&
        (!table || table.querySelectorAll("[data-ref]").length === 1)
      );
    })
    .flatMap((link) => link.dataset.ref ?? []);
  return [...new Set(ids)];
}

/** Finds the restore point under the pointer: its link, or its table row. */
export function refAt(target: EventTarget): string | undefined {
  if (!(target instanceof Element)) {
    return undefined;
  }
  const link =
    target.closest<HTMLElement>("[data-ref]") ??
    target.closest("tr")?.querySelector<HTMLElement>("[data-ref]");
  return link?.dataset.ref;
}

export function haveSameIds(a: string[], b: string[]) {
  return a.join() === b.join();
}
