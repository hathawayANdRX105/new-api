/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

// Page shells scroll an inner panel, not the window. The anchor a page hands
// over (its header) is often a sibling of that panel, so walking ancestors is
// not enough: fall back to the largest scrollable region inside the app main
// area. The resolved region is cached per root because the fallback reads
// getComputedStyle + scrollHeight for every descendant, which forces a layout
// flush; scrolling to an edge happens repeatedly on long lists.
let cachedRoot: HTMLElement | null = null
let cachedScroller: HTMLElement | null = null

function findScrollableRegion(root: HTMLElement): HTMLElement | null {
  if (cachedRoot === root) return cachedScroller
  cachedRoot = root
  cachedScroller = null
  root.querySelectorAll<HTMLElement>('*').forEach((element) => {
    const style = getComputedStyle(element)
    if (!/(auto|scroll)/.test(style.overflowY)) return
    if (element.scrollHeight <= element.clientHeight + 1) return
    if (!cachedScroller || element.scrollHeight > cachedScroller.scrollHeight) {
      cachedScroller = element
    }
  })
  return cachedScroller
}

export function scrollPageToEdge(anchor: HTMLElement | null, toTop: boolean) {
  let node: HTMLElement | null = anchor
  while (node) {
    const style = getComputedStyle(node)
    if (
      /(auto|scroll)/.test(style.overflowY) &&
      node.scrollHeight > node.clientHeight
    ) {
      break
    }
    node = node.parentElement
  }

  if (!node) {
    const root = document.querySelector<HTMLElement>('[data-slot=app-main]')
    if (root) node = findScrollableRegion(root)
  }

  const target = node ?? document.scrollingElement ?? document.documentElement
  target.scrollTo({ top: toTop ? 0 : target.scrollHeight, behavior: 'smooth' })
}