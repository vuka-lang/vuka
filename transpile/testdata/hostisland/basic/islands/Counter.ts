interface Props {
  count: number
  label?: string
  onPick?: (n: number) => void
}

export function mount(el: HTMLElement, props: Props, ctx: unknown) {
  el.textContent = String(props.count)
  return { update(next: Props) { el.textContent = String(next.count) }, unmount() {} }
}
