// The instance's highlight colour (--color, or the Account sheet): the header's name badge and a
// ring around the tab icon, so two crowsnests' tabs tell apart at a glance (Jeff, 2026-12-04).
//
// The one module allowed raw colours outside the theme tokens (themes/no-raw-colour.test.ts): the
// highlight is the user's own colour, the same in every theme, and the tab icon is the fixed brand
// mark of public/icons/crowsnest.svg.
import { useEffect } from "react";

/** Swatches far enough apart to tell tabs apart at favicon size. */
export const highlightSwatches = [
  "#e5484d",
  "#f76b15",
  "#ffc53d",
  "#46a758",
  "#12a594",
  "#0090ff",
  "#8e4ec6",
  "#d6409f",
];

/** Where the free colour picker starts when no colour is set. */
export const defaultCustomColor = "#0090ff";

/** Is this a highlight colour the server would hand out (#rrggbb)? */
export function isHighlightColor(color: string | undefined): color is string {
  return !!color && /^#[0-9a-f]{6}$/i.test(color);
}

/** Black or white, whichever reads better on the colour (WCAG relative luminance). */
export function textOn(color: string): "#000000" | "#ffffff" {
  const channel = (offset: number) => {
    const value = parseInt(color.slice(offset, offset + 2), 16) / 255;
    return value <= 0.03928 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
  };
  const luminance =
    0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5);
  // Contrast with black is (L+0.05)/0.05, with white 1.05/(L+0.05): they cross at L ≈ 0.179.
  return luminance > 0.179 ? "#000000" : "#ffffff";
}

/** The crowsnest mark (public/icons/crowsnest.svg), shrunk inside a ring of the colour. */
export function ringedIcon(color: string): string {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
<rect x="0" y="0" width="64" height="64" rx="16" fill="${color}"/>
<rect x="7" y="7" width="50" height="50" rx="10" fill="#08111b"/>
<g transform="translate(10.5 10.5) scale(0.66)" stroke-linecap="round">
<path d="M29 15v40" stroke="#e6edf5" stroke-width="4"/>
<path d="M7 56h44" stroke="#e6edf5" stroke-opacity="0.55" stroke-width="4"/>
<path d="M16 22h26l-4 11H20z" fill="#3ad3e6"/>
<path d="M41.5 13.5a14 14 0 0 1 6 9.5" stroke="#3ad3e6" stroke-width="3.5"/>
<path d="M47.5 7.5a22 22 0 0 1 9 15" stroke="#3ad3e6" stroke-opacity="0.55" stroke-width="3.5"/>
</g>
</svg>`;
}

const plainIcon = "/icons/crowsnest.svg";

/** Points the tab icon at the ringed mark while there is a colour, and back at the plain one. */
export function useHighlightIcon(color: string | undefined) {
  useEffect(() => {
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (!link) return;
    link.href = isHighlightColor(color)
      ? `data:image/svg+xml,${encodeURIComponent(ringedIcon(color))}`
      : plainIcon;
  }, [color]);
}
