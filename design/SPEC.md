# Game servers: interface spec

The mockup in `mockups/` is the reference for the look. This file is the reference for behaviour. Open `mockups/index.html` directly, no server needed. The **Demo** button in the navigation lists every state.

## 1. Principles

1. The default FygoOS window, 1100x596, is the reference: no page scroll there or above. Long parts scroll in their own frame.
2. Below 1100 px the page scrolls vertically and cards are as high as their content. Never a horizontal page scroll, from 320 px.
3. One filled button per page. Destructive actions are red, outlined, and ask first.
4. Nothing essential is only in a tooltip, a colour or a hover.
5. A right that is missing removes the control. Action rows are flex, so there is no hole.
6. Limits are stated honestly: what is enforced, what is only watched, what applies later.
7. Plain CSS and JS. No framework, no downloaded font or resource, no inline style, no `innerHTML`.

## 2. Tokens

| Token | Light | Dark | Use |
|---|---|---|---|
| `--bg` | #F4F5F7 | #111318 | page |
| `--card` | #FFFFFF | #1A1D24 | cards, rail |
| `--line` | #E2E5EA | #2C313B | separators only |
| `--edge` | #858E9C | #717B8C | borders of controls |
| `--text` / `--muted` | #15181D / #5A6372 | #E8EAEE / #A0A8B6 | text |
| `--accent` / `--on-accent` | #2563EB / #FFFFFF | #6B9BFF / #0D1320 | filled button, progress |
| `--accent-text` / `--sel` | #1D4ED8 / #EAF0FD | #A9C4FF / #25314C | links, selection, in progress |
| `--ok` / `--ok-soft` | #136C34 / #E6F4EA | #4ADE80 / #1B3427 | running |
| `--warn` / `--warn-soft` | #8F4506 / #FCEFE3 | #F0A35C / #37291E | conflict, almost full |
| `--bad` / `--bad-soft` | #B91C1C / #FDECEC | #F98B8B / #3A2226 | crash, error, delete |
| `--a1` to `--a6` | in `app.css` | in `app.css` | console colours |

- Theme: `prefers-color-scheme` (the gateway translates the FygoOS theme). `color-scheme` is set, so scrollbars follow. The classes `light` and `dark` on `<html>` exist only for the demo.
- Type: system fonts, 14/20 px. Page title 18, card title 15, help 13, table header 12. Code: Consolas, Menlo, monospace, 12.5. No text under 11.
- Space: 4, 8, 12, 14, 16, 24. Gap between cards 14, 12 in one column. Radius: control 8, card 12.
- Control height: 36. 44 up to 820 px wide, in landscape on a phone, and on any touch screen (`pointer: coarse`). 42 to 46 in full screen.
- Game logos: the official icon of each game, a local file, on a neutral tile so that it reads in both themes. It only names the game: next to the name, never recoloured (greyed only when the game cannot run), never used to dress the app. "Another game" and imported servers have the neutral icon. Sources and terms: `mockups/games/SOURCES.md`.
- The about text of the app (App Center description and README) says: "Game names and logos belong to their owners. This app is not affiliated with the publishers of the games, and not approved by them."

## 3. Grid and thresholds

Upper bounds are written `820.98px` and so on, so that no fractional width falls between two rules.

| Threshold | Below | At or above |
|---|---|---|
| 559 / 560 wide | Phone: bottom bar at any height, single-column forms, full-width buttons, dialogs from the bottom, server name above state and actions | Two-column forms, centred dialogs |
| 820 / 821 wide | One column, targets of 44 px, table rows stacked, usage under the tabs. Bottom bar if taller than 480 | Rail, two columns, real tables |
| 959 / 960 wide | Server table: the state is written with the game, under the name | State column |
| 1099 / 1100 wide | Page scrolls, sticky title, catalogue of 150 px cards | Page never scrolls, frames scroll, six cards on one row |
| 1399 / 1400 wide | Catalogue of six columns, one list of players at a time, list or editor, Form or File | As many 180 px cards per row as fit, three lists of players side by side, Settings in three columns, "This NAS" column on Servers, list and editor side by side, form and file side by side |
| 1699 / 1700 wide | 24 px margins | Content limited to 1600 px, centred. Bigger type if also 860 tall |
| 480 / 481 high (560 wide or more) | Landscape phone: rail, only the tabs stay in place, page scrolls | Normal rules |
| 699 / 700 high (1100 wide or more) | Rows of 56 px | Rows grow with the height (56 to 104), graphs grow. If also 1400 wide: a second row of cards takes the height left (help, limits, ports in use, graphs) |
| 859 / 860 high (1700 wide or more) | | Bigger controls, rows and logos |
| 1199 / 1200 high (1100 wide or more) | Content fills the height | Forms, help and Settings stop at 1180 px and are centred. The margin over and under them is under 100 px at 2560x1440. Lists, console, files and config still fill the height |

**Stacked rows, two levels.** Level 1: logo, name, state and game, actions. Level 2: players, ports, CPU, memory, disk, in five small columns with their label. Under 360 px the protocol of a port is only in the Ports tab. The name block is the link, 44 px high at least. The actions cell is last in the DOM and placed on level 1: the only other target of the row is the name, so the focus order is the visual order.

**Second row of cards.** It is built from data the app already has, or it is help. Nothing there is needed to finish a task, so smaller windows do without it (Ports and Add server keep it from 1100 px, where it fits). The graphs over one hour or one day need a small history from the API. Without it, leave the graph out.

## 4. Navigation

Servers, Add server (administrators only). Rail of 64 px with labels, or bottom bar with labels. The rail is before the page in the DOM and the bar after it: `placeNav()` moves the `nav` when the layout changes, so the focus order follows the screen without CSS `order`. A "Skip to content" button comes first with the rail. Safe areas: top on the whole app, left in the rail or the page, right in the page, bottom in the bar or under the page.

Routes: `#/servers`, `#/add`, `#/add/<game>`, `#/add/import`, `#/add/import/review`, `#/server/<id>/<console|files|config|ports|players|settings>`. After a page change the focus goes to the title. Inside a page, a new render keeps focus, caret and scroll. If the focused control is gone:

| After | Focus goes to |
|---|---|
| Start, stop, restart in the list | the name of that server |
| Start, stop, restart in the header | the current tab |
| Opening a folder | its first entry, or the frame if empty |
| Opening a file | the text, once loaded |
| Closing a file | the first entry of the list |
| Kick, ban | the list of connected players |
| Fixing a port | that port |
| Cancelling a dialog | the button that opened it |

## 5. Pages

### Servers
- Summary: running, players, CPU used, memory used.
- Table (scrolls): game and name, state, players, ports, **CPU, memory and disk used of the limit**, actions. Disk is shown for every state, CPU and memory show 0 when not running. At 90% of a limit the bar takes the warning colour.
- Actions: Start, or Restart and Stop, or Force stop while stopping. None while installing or starting.
- From 1400 px: "This NAS" and "Ports in use". Names wrap, never cut. From 700 px high also: CPU and memory over the last hour.
- States: loading (skeleton), no server, app not answering, runtime unavailable (state "Unknown", actions disabled, cause and action in the notice).

### Add server
- Catalogue: a card has the logo, the name, one tag per architecture (`x86-64`, `ARM64`) and the button. Nothing else. The logo is the official one. Order: Minecraft Java, Terraria, Factorio, Mindustry, Valheim, Another game (neutral icon, no tag), always the last card.
- Card: about 165 px high, 180 px wide at most, logo of 48 px. The grid starts at the top left and cards never stretch. Up to 820 px: one line per game, logo, name and tags, button of 44 px on the right.
- Under the cards, from 1100 px: How it works, Limits of your servers, Ports in use. They help to choose the resources and the port of the next step. From 1400 px wide and 860 high also: CPU and memory of the NAS over the last hour. Below 1100 px: nothing.
- On a NAS whose architecture is not in the tags, the game is greyed, after the others and before Another game, without a button, and says "Does not run on this NAS".
- Advised memory, licence and Steam account are in the form, not on the card.
- Form: server (name, variables of the game) and **Resources** (below), then the port. A free port is proposed. A conflict names the other server and offers a free port.
- Licence: a dialog after Continue. **The box is never ticked in advance, not even on a second attempt.** The server must record the acceptance, not only the interface.
- Import: egg by file or address, or a custom image. Reading an egg runs nothing.
- Review: name, author, image, start command, ports, variables, Resources, the complete script. Hidden and reordering characters are written out, as `[U+202E]`. Install needs the box, never ticked in advance.

### Resources (creation, import review, Settings)

| Field | Input | Default | Limits | Help, always visible |
|---|---|---|---|---|
| CPU, cores | number, step 0.5 | from the game | 0.5 to the cores of the NAS | "This NAS has 4 cores." |
| Memory | number, GB or MB | advised for the game | need of the game to memory of the NAS | "Advised: 2 GB. 6.5 GB free of 16 GB." |
| Storage, GB | whole number | from the game | need of the game, or size already used, to free space | "412 GB free on the volume." and the kind of limit |

- Number fields only, no slider. Changing the unit converts the value.
- Outside the limits: error under the field, no submit, focus on the first wrong field. More memory than is free: warning, submit allowed.
- Kind of storage limit, given by the API as `diskMode`:
  - `strict`: "The server cannot write more than this size."
  - `watched`: "The server is stopped when it reaches this size."
- In Settings: "Applies at the next restart."

### Server
Header: back, name (wraps, never cut), state, actions. Tabs, then CPU, memory and disk used of the limit.

| Tab | Content | Scrolls | States |
|---|---|---|---|
| Console | Output, command, address, graphs | Output | installing (step, progress), starting, running, stopping, stopped, crashed (cause, link to the limits), storage almost full, no output |
| Files | Breadcrumb, list, editor, upload, download (folder as ZIP) | List, editor | loading, empty, error, not saved |
| Config | Form, and the raw file | Form, file | changes on one side lock the other until Save or Discard |
| Ports | Ports, conflicts, ports to open on the router, help | Table, help | conflict with another server, same port twice in this server, read only |
| Players | Connected, whitelist, operators, banned | Both lists | stopped, nobody, "Not supported by this game" |
| Settings | Resources, update, backups ("Later"), delete | The page of cards | runtime unavailable |

Console: keeps the last 1000 lines. Follows the output until the user scrolls up, then shows "Latest". Up and Down recall commands. Colours only, every other escape sequence is removed. Long lines wrap.

Files: the interface never offers a path above the server folder. That is not a protection: the server must check every path, links included.

Ports: a conflict is the same number and the same protocol, in another server or in this one. A port used twice in one server is marked Conflict on both lines and said once. It is not offered as a port to open until it is fixed.

Names: a server name with a hidden or reordering character is refused when typed. A name that comes from elsewhere is shown with these characters written out, and isolated (`unicode-bidi`).

### Rights

| Right | Gives |
|---|---|
| `view` | Servers, Console (read only), Ports (read only), Players (read only) |
| `console` | Send commands, manage players |
| `files` | Files, Config |
| `power` | Start, restart, stop, force stop |
| `admin` | Add, import, change ports, Settings |

The interface only hides. The server must check each right.

## 6. Exact texts

| Where | Text |
|---|---|
| Runtime | **Server runtime unavailable** / "The container service of this NAS is not running. Open App Center, start Docker, then check again. Your servers and their files are safe." / Check again |
| Architecture | "Does not run on this NAS" |
| Licence | **Minecraft End User Licence Agreement** / "Mojang requires you to accept its licence before a Minecraft server can run. This app cannot accept it for you." / "I have read the Minecraft End User Licence Agreement and I accept it." / Accept and install |
| Licence, box not ticked | "Tick the box to accept the licence, or cancel." |
| Import review | **This runs code from an unknown author** / "Nobody has checked it. The script and the server run on your NAS with access to the internet and to the folder of this server. Install only what you understand or trust." / "I have read this and I trust its author." |
| Memory too low | "Minecraft Java needs at least 1 GB." |
| Storage not whole | "Choose a whole number of GB." |
| Hidden character | "This name holds a hidden character. Delete it and type it again." |
| Memory over free | "Only 6.5 GB is free now. The NAS can become slow." |
| Storage under use | "The server already uses 3.1 GB. Choose at least 4 GB." |
| Storage almost full | **Storage is almost full** / "4.6 GB used of 5 GB." and the text of the storage limit |
| Port conflict | "25565 TCP is already used by Family survival." / Use 25566 |
| Port used twice | **2456 UDP is used twice by this server** / "Server list and Game need two different ports. The server cannot start." / Use 2457 |
| Command, server stopped | "Not running" |
| Stop with players | "3 players are connected and will be disconnected. The game saves first." |
| Force stop | "The game does not get the time to save. What happened since the last save is lost." |
| Delete | **Delete this server?** / "The world, the settings and every file of this server are deleted from the NAS. This cannot be undone." / "Type the name of the server to confirm" / Delete forever |

The import text must stay true to the sandbox that is built. Change it if a container gets less, or more, than the internet and its own folder.

## 7. Accessibility

- Visible focus of 2 px on every control. Focus order is visual order.
- Tabs: `tablist`, `tab`, `tabpanel`, one tab stop, arrows, Home and End.
- Console: `role="log"`, polite. A busy server can flood a screen reader, so batch additions (one per second at most).
- Toasts are repeated in a `role="status"` region. Errors are linked to their field by `aria-describedby`.
- Game logos have an empty `alt`: the name is always written next to them.
- Dialogs: native `<dialog>`, focus kept inside, Escape closes, focus returns. A destructive button never gets the first focus.
- Tables keep explicit roles, because stacked rows change `display`.
- Text contrast AA (4.5) in both themes. State is always written, never only a colour.
- `prefers-reduced-motion` stops animations.

## 8. Library needs

None for the first version.

- **Console, xterm.js**: useful only if a game draws a full-screen terminal or needs a real TTY (cursor moves, completion). A log with colours does not. It also makes text wrapping, selection on phones and screen readers harder.
- **Editor, CodeMirror 6**: would add line numbers, search and syntax errors. Worth a decision if people edit long YAML or JSON files. If added, it is bundled in the package, never downloaded.

## 9. For the developer

- Replace `MOCK` and each function of `api`, remove `demo()`, `demoPanel()` and its button.
- `render()` rebuilds a page after a route or state change. The poll only patches numbers through `live`. Typed values live in `drafts` and survive a render.
- The graphs stretch with CSS, so they need no redraw on resize. Their values are fixed in the mockup.
- The media query of the bottom bar is in `app.css` and in `barQuery` of `app.js`. Change both.
- A graph needs a history: CPU and memory of the NAS and of each server over one hour, players over one day.
- Game facts (memory, architecture, ports) in `MOCK` follow the V1 proposal. Needs under the advised memory (`memMin`), storage and ports are placeholders to check.
- Always write third-party text with `h()` or `textContent`.

## 10. QC checklist

Sizes, each page, light and dark:
- [ ] 320x568, 390x844, 844x390, 768x1024, 900x596, 1100x596, 1519x784, 1920x1080, 2560x1440
- [ ] Widths 559/560, 820/821, 959/960, 1099/1100, 1399/1400, 1699/1700
- [ ] Heights 480/481, 699/700, 1199/1200
- [ ] From 1100x596: no page scroll, nothing cut at the bottom
- [ ] Below: no horizontal scroll, no overlap
- [ ] 1519x784, 1920x1080, 2560x1440: no large empty zone, help and graphs fill the height left
- [ ] Live resize across every threshold, both ways, with a file open and a form half filled

Input:
- [ ] Every page usable with the keyboard only, focus always visible, never lost after an action
- [ ] Zoom 200% at 1100x596 (acts as 550x298)
- [ ] Focus order is the visual order with the bar and with the rail, also after a live resize
- [ ] Focus after each action of section 4
- [ ] Targets of 44 px on narrow and touch screens, 1180x820 touch included, no iOS zoom on focus
- [ ] Safe areas on a phone with a notch, portrait and landscape: nothing under the notch
- [ ] On-screen keyboard: the command field and dialog buttons stay reachable

Content:
- [ ] Name of 80 characters, very long path, console line of 2000 characters, 40 servers
- [ ] HTML in a server name, file name, player name, console line and egg stays text
- [ ] Hidden characters in an egg are written out, refused in a server name
- [ ] Same port twice in one server: conflict on both lines
- [ ] Console stays at the bottom after a resize, if it was there
- [ ] Catalogue cards: logo, name, architecture tags, button only. Logos readable in light and dark
- [ ] Each state of section 5, each right of the table alone

Resources:
- [ ] Creation, import review and Settings have CPU, memory and storage, with defaults from the game
- [ ] Empty, 0, negative, below the need, above the NAS, CPU 0.3, storage 2.5: error under the field, no submit
- [ ] Memory over the free memory: warning, submit allowed
- [ ] GB to MB and back keeps the value
- [ ] Storage below the size already used is refused
- [ ] Both storage texts, and the text matches what the volume really does
- [ ] Usage of the limit in the list and in the header, warning at 90%

Consent and deletion:
- [ ] Licence box empty at every opening, install refused without it
- [ ] Import box empty at every opening, install refused without it
- [ ] Delete refused if the name differs
- [ ] Direct API calls without consent, right or valid path are refused by the server
