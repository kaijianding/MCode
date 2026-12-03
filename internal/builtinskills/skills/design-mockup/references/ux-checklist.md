# UX Self-Check Checklist

Adapted from ui-ux-pro-max (https://github.com/nextlevelbuilder/ui-ux-pro-max-skill, MIT License, Copyright (c) 2024 Next Level Builder)

## Accessibility
- [ ] Body text contrast against background >= 4.5:1; large text and key icon boundaries >= 3:1 (check both light and dark modes)
- [ ] Do not rely on color alone to convey status or meaning; pair with text or inline SVG icons
- [ ] Icon-only buttons have `aria-label` or an accessible name; decorative icons set `aria-hidden="true"`
- [ ] Interactive controls have a clearly visible keyboard focus ring that is not obscured by sticky bars or overlays
- [ ] Modals and drawers support closing via Esc or a close button, and focus order follows visual reading order

## Interaction and Feedback
- [ ] Do not expose primary actions only on hover; core actions trigger on click or Enter
- [ ] Clickable target areas are large enough (at least 24x24 CSS px on web), spaced to prevent misclicks, and set `cursor: pointer`
- [ ] Controls have clear visual states for default, hover, active, and disabled; disabled states are non-clickable
- [ ] Prevent duplicate submissions during async operations; draw loading, empty, and error states in the mockup
- [ ] Highlight one primary CTA per view; use danger color and a confirmation modal before destructive actions, and provide recovery paths in error messages

## Layout
- [ ] Follow the project token spacing rhythm and hierarchy; separate groups with whitespace instead of excessive dividers
- [ ] Control desktop body line length (about 60-75 characters); long URLs and IDs wrap cleanly without breaking containers
- [ ] Avoid nested scrolling that interferes with main scrolling; sticky or fixed bars do not obscure content or focus below
- [ ] Wrap tags, badges, and filter chips first when space is tight; make overflow summaries interactively expandable
- [ ] Keep overlay and modal `z-index` layering clear, with backdrop scrims strong enough to keep foreground content readable

## Typography and Color
- [ ] Use the project's real tokens strictly for all colors, font sizes, border radii, and shadows; do not hardcode random colors
- [ ] Establish hierarchy with font size, weight, and spacing; do not add extra taglines or helper copy
- [ ] Use tabular figures (`tabular-nums`) for data columns, prices, counts, and timers to avoid layout jitter
- [ ] Wrap list and table text before truncating; when ellipsis is required, provide a way to view the full content
- [ ] Use inline SVGs with consistent stroke width and sizing across the same hierarchy; do not use emojis

## Motion
- [ ] Use smooth transitions for expand/collapse, toggles, and overlays, with exit durations shorter than enter durations
- [ ] Animate only `transform` and `opacity` to avoid layout reflows or jitter
- [ ] Make animations interruptible without blocking user input; derive state from the target state rather than animation-end events
- [ ] Respect `prefers-reduced-motion` and the in-app reduce-motion setting; disable motion or jump to the end state when enabled

## Forms
- [ ] Every input has a visible `<label>` (do not rely on placeholder alone), and required fields are clearly marked
- [ ] Validate on blur rather than on every keystroke; place error messages next to the field and link via `aria-describedby`
- [ ] Show a focusable error summary at the top when multiple validations fail, while keeping inline errors next to fields
- [ ] Distinguish read-only and disabled states visually and semantically; provide a show/hide toggle for password fields

## Navigation
- [ ] Keep navigation placement consistent across pages, with clear active-state highlighting for the current location
- [ ] Include both icons and text labels on navigation items; collapse excess actions into a "More" overflow menu
- [ ] Separate destructive navigation items (sign out, delete, etc.) visually and spatially from regular navigation
- [ ] Preserve scroll position and filter state on back navigation; provide breadcrumbs when page depth exceeds three levels
