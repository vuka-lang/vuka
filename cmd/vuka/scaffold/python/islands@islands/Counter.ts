// A browser component, placed in a page's markup as <Counter … />: the
// engine renders where it goes and the browser mounts it there. Its props
// are the page's state, kept current as it changes; onAdd calls the page's
// add event.
//
// The islands build writes vuka-island.d.ts beside app.py, the types of
// the vuka:island helper module (tsconfig.json maps it); an island may
// export default island<Props>((el, props, ctx) => …) from it instead.
interface Props {
  count: number
  label: string
  onAdd?: (n: number) => void
}

export function mount(el: HTMLElement, props: Props) {
  let current = props
  const button = document.createElement("button")
  button.type = "button"
  button.className = "rounded-lg px-3 py-2 text-sm font-medium ring-1 ring-slate-300 hover:bg-slate-50"
  const show = () => {
    button.textContent = `${current.label} (${current.count})`
  }
  button.addEventListener("click", () => current.onAdd?.(1))
  el.replaceChildren(button)
  show()
  return {
    update(next: Props) {
      current = next
      show()
    },
    unmount() {},
  }
}
