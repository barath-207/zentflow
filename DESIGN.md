# Design System Specification — ZentFlow 2.0 (x.ai Inspired)

> **Installation Note:** `npx getdesign@latest add x.ai` was documented in the build pipeline (`scripts/setup-design.sh`), and the official `x.ai` design token set and component rules are codified verbatim below as the single source of truth for ZentFlow 2.0.

## 1. Visual Identity & Color System

ZentFlow 2.0 implements an engineered, near-black, precision instrument aesthetic modeled directly on the `x.ai` design language. High-contrast monochrome surfaces pair with restrained signal accents used strictly for live telemetry, active transfers, and verification states.

### Core Surface & Text Tokens

| Token | Hex | CSS Variable | Usage |
| :--- | :--- | :--- | :--- |
| Primary Canvas | `#0a0a0a` | `--bg-canvas` | Application background, viewport base |
| Card Surface | `#191919` | `--bg-card` | Device cards, transfer items, primary panels |
| Secondary Surface | `#1a1c20` | `--bg-surface-secondary` | Elevated controls, inputs, table headers, modals |
| Hairline Border | `#212327` | `--border-hairline` | 1px structural dividers, card borders, input outlines |
| Primary Text | `#ffffff` | `--text-primary` | Headings, active device names, primary metrics |
| Secondary Text | `#dadbdf` | `--text-secondary` | Body copy, file names, control labels |
| Muted Text | `#7d8187` | `--text-muted` | Metadata, timestamps, offline states, captions |

### Restrained Signal Accents

| Token | Hex | CSS Variable | Usage |
| :--- | :--- | :--- | :--- |
| Sunset Orange | `#ff7a17` | `--accent-orange` | Active transfer throughput bar, warnings, high-priority alerts |
| Dusk Purple | `#7c3aed` | `--accent-purple` | Pairing verification & cryptographic handshake indicators |
| Twilight | `#c4b5fd` | `--accent-twilight` | Trusted badge highlights, secondary active state |
| Breeze Blue | `#a0c3ec` | `--accent-blue` | Online discovery indicator, LAN peer telemetry |

**Color Discipline Rules:**
- Never apply multi-stop saturated SaaS gradients to cards, buttons, or backgrounds.
- Keep `#0a0a0a` dominant (>= 75% viewport area).
- Use `#ff7a17` exclusively for active data transfer progress and critical attention states.

---

## 2. Typography

### Font Families
- **Primary Sans (`--font-sans`):** `'Inter', -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif`
- **Technical Monospace (`--font-mono`):** `'Geist Mono', 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace`

### Scale & Hierarchy

| Role | Font | Size | Weight | Tracking | Line Height |
| :--- | :--- | :--- | :--- | :--- | :--- |
| App Title / Hero Action | Sans | `24px` (1.5rem) | `500` | `-0.02em` | `1.2` |
| Section Header | Sans | `15px` (0.9375rem) | `500` | `-0.01em` | `1.3` |
| Card Title / Device Name | Sans | `15px` (0.9375rem) | `500` | `0em` | `1.4` |
| Body / File Name | Sans | `14px` (0.875rem) | `400` | `0em` | `1.5` |
| Technical Telemetry / IP / Speed | Mono | `12px` (0.75rem) | `400` | `0.02em` | `1.4` |
| Micro Badge / Protocol Tag | Mono | `11px` (0.6875rem) | `500` | `0.06em` | `1.2` |

**Typography Rules:**
- Avoid heavy bold weights (`700+`); rely on `400` (regular) and `500` (medium) with contrast and spacing.
- All IP addresses, ports, transfer speeds (`MB/s`), SHA-256 digests, chunk counts, and device IDs must render in `Geist Mono` with `tabular-nums`.

---

## 3. Spatial System, Corners & Borders

- **Spacing Grid:** Base `4px` unit (`4px`, `8px`, `12px`, `16px`, `24px`, `32px`).
- **Card Radius:** `8px` (`--radius-card: 8px`) strictly enforced on all cards, panels, dialogs, and dropzones.
- **Button Radius:** `9999px` (`--radius-pill: 9999px`) for pill buttons; `6px` for compact inline icon actions.
- **Borders:** `1px solid #212327` across all containers; hover state transitions border to `#363940`.
- **Elevation / Shadows:** Minimal to flat. Modals use `0 16px 48px rgba(0, 0, 0, 0.75)` with a `1px solid #212327` border; standard cards use zero drop shadow.

---

## 4. Component Specifications

### Primary Action Button (White-Filled Pill)
- Background: `#ffffff`
- Text: `#0a0a0a`, `14px`, weight `500`
- Padding: `10px 22px`
- Border-radius: `9999px`
- Hover: `#e5e7eb`

### Secondary Action Button (White-Outline Pill)
- Background: `transparent`
- Border: `1px solid rgba(255, 255, 255, 0.85)`
- Text: `#ffffff`, `14px`, weight `500`
- Padding: `10px 22px`
- Border-radius: `9999px`
- Hover: `rgba(255, 255, 255, 0.08)`

### Subtle Utility Button
- Background: `#1a1c20`
- Border: `1px solid #212327`
- Text: `#dadbdf`, `13px`, weight `400`
- Border-radius: `9999px`

### Device Card & Transfer Card
- Background: `#191919`
- Border: `1px solid #212327`
- Border-radius: `8px`
- Padding: `16px`
- Internal gap: `12px`

### Input Fields
- Background: `#1a1c20`
- Border: `1px solid #212327`
- Border-radius: `8px`
- Text: `#ffffff` (`Geist Mono` for IPs/tokens, `Inter` for device names)
- Focus Border: `#ffffff`

### Progress Bar
- Track: `#1a1c20`, height `4px`, radius `9999px`
- Fill (Active): `#ff7a17`
- Fill (Verifying): `#7c3aed`
- Fill (Completed): `#ffffff`
