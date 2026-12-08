interface Props {
  picked: string
  double: number
  label?: string
}

export function mount(el: HTMLElement, props: Props, ctx: unknown) {
  el.textContent = props.picked
  return { update(next: Props) { el.textContent = next.picked }, unmount() {} }
}
