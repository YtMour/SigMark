---
version: alpha
name: Mint Clover
description: "A calm dark-mode wellness style: a pitch-black stage, soft charcoal rounded cards, a warm-white editorial serif for every prompt and title, and one luminous mint-emerald gradient that is reserved for progress, the organic sprout emblem and selected chips. Actions are a pure-white capsule with black ink; everything secondary is a quiet charcoal pill."
colors:
  primary: "#4CE09D"
  primary-high: "#8EEDB4"
  primary-low: "#2EB878"
  primary-deep: "#0F2A1E"
  cta: "#FFFFFF"
  cta-ink: "#000000"
  dark:
    stage: "#070809"
    card: "#151719"
    chip: "#1D2024"
    raised: "#26292E"
    hairline: "#2A2D31"
    ink: "#F4F1EA"
    text: "#D9D6CF"
    secondary: "#8D9196"
    tertiary: "#5C6065"
  light:
    stage: "#F6F5F1"
    card: "#FFFFFF"
    chip: "#ECEBE6"
    raised: "#E2E1DB"
    hairline: "#E0DED8"
    ink: "#101213"
    text: "#2A2D30"
    secondary: "#6E7277"
    tertiary: "#A3A6AA"
    primary-on-light: "#1FA567"
typography:
  hero-prompt: { fontFamily: New York, fontSize: 34px, fontWeight: 600, lineHeight: 1.08, letterSpacing: -0.4px }
  detail-title: { fontFamily: New York, fontSize: 38px, fontWeight: 700, lineHeight: 1.05 }
  page-title: { fontFamily: New York, fontSize: 34px, fontWeight: 600, lineHeight: 1.1 }
  card-title: { fontFamily: New York, fontSize: 26px, fontWeight: 600, lineHeight: 1.15 }
  section-head: { fontFamily: New York, fontSize: 22px, fontWeight: 600, lineHeight: 1.2 }
  question: { fontFamily: SF Pro, fontSize: 20px, fontWeight: 400, lineHeight: 1.25 }
  cta: { fontFamily: SF Pro, fontSize: 18px, fontWeight: 600, lineHeight: 1.0 }
  row-title: { fontFamily: SF Pro, fontSize: 17px, fontWeight: 600, lineHeight: 1.25 }
  chip: { fontFamily: SF Pro, fontSize: 16px, fontWeight: 400, lineHeight: 1.0 }
  body: { fontFamily: SF Pro, fontSize: 15px, fontWeight: 400, lineHeight: 1.4 }
  meta: { fontFamily: SF Pro, fontSize: 13px, fontWeight: 400, lineHeight: 1.3 }
  eyebrow-caps: { fontFamily: SF Pro, fontSize: 13px, fontWeight: 500, letterSpacing: 1.4px }
rounded:
  tag: 12px
  row-card: 24px
  card: 28px
  panel: 32px
  full: 9999px
spacing:
  screen-margin: 20px
  panel-margin: 14px
  card-padding: 20px
  chip-height: 40px
  chip-gap: 8px
  cta-height: 58px
  section-gap: 26px
---

# Design System: Mint Clover (iOS)

All dimensions are iOS points (1px = 1pt), reference device iPhone 17 Pro (402pt). The example product is **Solstice**, a breathwork & somatic check-in companion; the style transfers to any calm, reflective daily-ritual app.

## 1. Visual Theme & Atmosphere

Mint Clover is a dark room with one soft green light in it. The stage is near-pure black (`#070809`) edge to edge; content sits on **charcoal cards** (`#151719`) with very generous continuous corners (24–32pt) and no borders or shadows — the only separation is the two-step lift from black to charcoal. Typography is split in two voices: a **warm-white editorial serif** (New York, semibold) asks the questions and names things ("How steady does today feel?", "Recovery breakdown"), while SF Pro regular does all supporting work.

Colour is rationed. The **mint gradient** (`#8EEDB4 → #4CE09D → #2EB878`, top-to-bottom or angular) appears only on: the progress ring, the sprout emblem, the donut chart, selected chips and the active tab glyph. It glows because nothing else competes with it. The primary action is never mint — it is a **pure white capsule with black text**, the brightest object on the screen.

**Key Characteristics:**
- Pitch-black stage, charcoal cards, charcoal pills — three greys, nothing else neutral
- New York serif for prompts, titles and big numbers; SF Pro for everything else; sentence case except the one letter-spaced caps streak/date pill
- One mint gradient reserved for progress, emblem, chart and selection
- White capsule primary CTA, black ink, 58pt, full width at the bottom of detail screens
- Organic emblem: a three-leaf sprout built from rounded capsules, filled with the mint gradient
- Thick (30pt) round-capped progress ring on a charcoal track as the home hero
- Breathing room: centred hero composition on home and detail, left-aligned lists elsewhere

## 2. Color Palette & Roles

| Token | Dark | Light | Role |
|---|---|---|---|
| Stage | `#070809` | `#F6F5F1` | Only page background |
| Card | `#151719` | `#FFFFFF` | Panels, row cards, input fields |
| Chip | `#1D2024` | `#ECEBE6` | Tag pills, icon circles, ring/day-dot fills |
| Raised | `#26292E` | `#E2E1DB` | Selected segment inside a segmented pill |
| Hairline | `#2A2D31` | `#E0DED8` | Legend dividers, tab-bar top edge (0.5pt) |
| Ink | `#F4F1EA` | `#101213` | Serif titles, row titles, values |
| Text | `#D9D6CF` | `#2A2D30` | Chip labels, body |
| Secondary | `#8D9196` | `#6E7277` | Subtitles, durations, inactive tab glyphs |
| Tertiary | `#5C6065` | `#A3A6AA` | Placeholders, disabled chevrons |
| Mint | `#4CE09D` | `#1FA567` | Accent (see rules) |
| Mint Deep | `#0F2A1E` | `#DDF6E8` | Background of a "done" status circle |

Chart ramp (dark): `#4CE09D`, `#2EB878`, `#1F6E4C`, `#B9F5D2` — all one hue, stepped by lightness. No reds, no purples, no second accent. Selected chips are solid mint with black-stage ink.

## 3. Typography Rules

| Role | Font | Size | Weight | Colour |
|---|---|---|---|---|
| Hero prompt | New York | 34 | 600 | Ink, centred, 2 lines |
| Detail title | New York | 38 | 700 (line 1 italic Ink, line 2 bold Mint) | |
| Page title | New York | 34 | 600 | Ink |
| Card title | New York | 26 | 600 | Ink |
| Big figure | New York | 46 | 600 | Ink, chart centre |
| Section head | New York | 22 | 600 | Ink |
| Question | SF Pro | 20 | 400 | Ink |
| CTA | SF Pro | 18 | 600 | Black on white |
| Row title | SF Pro | 17 | 600 | Ink |
| Chip | SF Pro | 16 | 400 | Text |
| Body | SF Pro | 15 | 400 | Secondary, +2pt leading |
| Meta | SF Pro | 13 | 400 | Secondary, tabular digits for durations |
| Caps pill | SF Pro | 13 | 500, +1.4 tracking | Text |

Principles: serif asks/names, sans informs. The detail title pairs an italic Ink word with a bold Mint word — the only place mint is text (plus the small "Recommended now" status line).

## 4. Component Stylings

- **White CTA**: Capsule, 58pt, full width minus 20pt margins, `#FFFFFF`, label 18/600 black. Compact variant 42pt with a play glyph inside cards. One per screen.
- **Chip / Tag Pill**: Capsule, 40pt, 16pt horizontal padding, Chip fill, Text label. Selected = solid Mint fill, Stage-coloured label. A leading 40pt circular "+" chip adds custom tags. Small 24pt tag variant inside rows (12/500).
- **Segmented pill**: Card capsule with 4pt inset; selected segment is a Raised capsule with Ink semibold label.
- **Date-range pill**: 48pt Card capsule, chevrons in Secondary/Tertiary, caps tracked date in Ink.
- **Progress ring**: 290pt, 30pt stroke, Card track, angular mint gradient trimmed to progress, round caps, starts at 12 o'clock. Centre: 64pt white circle with a light "+" glyph, label "Check in", meta line below.
- **Day strip**: 7 columns, letter (13pt) above 42pt Card circle; logged days show a 24pt sprout, today is ringed in 1.5pt mint at 70%.
- **Row card**: 24pt radius Card, 16pt padding, 46pt Chip status circle (done = Mint Deep fill + mint check), title + one-line subtitle + small tag, trailing duration.
- **Journal field**: 92pt Card, 30pt radius, title + placeholder, trailing 46pt outlined circle with pencil glyph.
- **Donut chart**: 34pt stroke, butt caps, 1.6° gaps, mint ramp; serif big figure + sans label centred; legend rows 40pt on hairlines.
- **Tab bar**: 4 bare light-weight glyphs (22pt) on solid Stage, 0.5pt hairline top, 36pt fade above; active glyph Mint with a 4pt mint dot below.
- **Sprout emblem**: three rounded capsules (two splayed ±52°, one upright) plus a short stem capsule, unioned, mint gradient top→bottom. Sizes 24 / 40 / 54 / 120pt.

## 5. Layout Principles

- Screen margin 20pt; stats panels use 14pt so the big panel reads nearly full-bleed.
- Home and detail are centred compositions (strip → prompt → hero → pills); feed and stats are left-aligned stacks of cards.
- Vertical rhythm: 26pt between sections, 10–12pt between cards, 8pt between chips.
- Bottom 100–130pt reserved for tab bar or floating CTA with a stage fade.

## 6. Depth & Elevation

Flat. Depth = black → charcoal → chip grey. No shadows, no blur materials, no strokes on cards. The only "glow" is the mint gradient's own lightness ramp.

## 7. Do's and Don'ts

**Do** keep mint to progress/emblem/selection; use the white capsule for the one primary action; let the serif carry personality; leave generous black space around the hero.
**Don't** add a second accent colour, purple gradients, coloured header bands, card borders or drop shadows; don't make the CTA mint; don't set chips below 15pt; don't use all-caps beyond the single tracked pill.

## 8. Responsive Behavior

Ring scales to ~72% of screen width (min 240pt). Chips wrap into rows; feed filter row scrolls horizontally. On small phones hero prompt drops to 30pt and the detail emblem to 96pt. Dynamic Type grows sans text; serif titles cap at 1.3×.

## 9. Agent Prompt Guide

"Pitch-black #070809 stage, #151719 charcoal cards with 24–32pt continuous corners, warm-white New York serif prompts, SF Pro supporting text, one mint gradient #8EEDB4→#4CE09D→#2EB878 used only for progress ring, sprout emblem, donut and selected chips, #1D2024 capsule chips, pure white capsule CTA with black label, bare glyph tab bar with mint active dot. Calm, roomy, no shadows."
