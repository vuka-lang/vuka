export function mount(el, props) {
  el.textContent = props.symbol
  return { update(p) { el.textContent = p.symbol }, unmount() {} }
}
