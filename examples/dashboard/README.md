# dashboard

"Frosted graphite": an analytics dashboard, dark first, with three panes of glass
over a wallpaper and one amber accent. It shows a large screen built on package
`kit` in a look of its own, and how to keep `backdrop-blur` cheap.

| Dark | Light |
|---|---|
| ![dark](testdata/overview_dark_x1.png) | ![light](testdata/overview_light_x1.png) |
| ![board](testdata/board_dark.png) | ![palette](testdata/palette_light.png) |

Below 900 px, a phone or a tablet upright, it is one column: the panes scroll as
one page, the rail is a bar at the bottom, the tables have two columns and the
board's cards scroll under a finger that goes up or down (one that starts
sideways drags them, and each card's menu moves it too).

![phone](testdata/overview_phone_x1.png)

## Run it

```sh
CGO_ENABLED=0 go run ./examples/dashboard                      # a window, 1440x900
TELA_RENDERER=cpu CGO_ENABLED=0 go run ./examples/dashboard    # drawn on the CPU, where the GPU draws it (Linux, Windows)
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/dashboard  # the browser
CGO_ENABLED=0 go run ./cmd/tela snapshot --size 1440x900 --scale 2 --dark --preview "4 Command palette" -o dashboard.png ./examples/dashboard
```

Previews: `1 Overview`, `2 Board`, `3 Tasks`, `4 Command palette`,
`5 Report dialog`, `6 Toast`, `7 Orders`. `TELA_DEBUG=fps` shows frame times.

## How it is organized

The tasks are data of the app: `model.go` has `Sprint` (the tasks and the column
of each, with their rules), and `state.go` has the hook that holds it, with an
action for each thing the user can do. `state.go` also has the little that
several parts of the screen share: the view that shows and the two dialogs.
Everything else is a `UseState` in the component that uses it
([App structure](../../docs/wiki/App-Structure.md)).

| File | What is in it |
|---|---|
| `main.go` | `App` and the previews |
| `page.go` | The panes, and the view that shows |
| `model.go`, `state.go`, `data.go` | The rules, the actions and the sample data |
| `shell.go` | The wallpaper, the rail and the top bar |
| `overview.go`, `orders.go`, `pulse.go` | The overview, the orders and the right pane |
| `tasks.go`, `board.go`, `dialogs.go` | The table, the board and the task dialogs |
| `commands.go`, `palette.go` | The commands, and the palette that shows them |
| `report.go` | The report dialog |
| `theme.go` | The theme and the kit's recipes |

## What it teaches

| Topic | What to look at | Where |
|---|---|---|
| A recipe of your own | The kit's theme with graphite tokens (`pane`, `pane-border`, `menu`, `accent-text`), `kit.DefaultStyle()` edited and applied with `kit.StyleProvider` | `theme.go` |
| Sliding indicators | `LayoutID` under the metric tabs and the rail, `kit.ToggleGroup`'s `Indicator` | `overview.go`, `shell.go` |
| Numbers and bars that move without builds | `tela.UseSpring` read by `h.TextFn`, `tela.HeightFn` and `kit.Progress{ValueFn}` | `overview.go`, `tasks.go` |
| A table and a board of the same model | Sorting, `AnimateLayout` cells, drag between columns, `kit.DropdownMenu` and `kit.ContextMenu` with the same items, dialogs and toasts | `tasks.go`, `board.go`, `dialogs.go` |
| Widgets of your own with `aria` | The command palette (`UseOverlay`, `UseDialog`, `UseCombobox`; the input keeps the focus) and tooltips (`UseTooltipTrigger` with `UseFloating`), with no kit component | `palette.go` |
| One layout for desktop and phone | `max-lg:`, `max-[900px]:`, `max-sm:` and `pointer-coarse:` classes; an element that has a size only below a width, read with `tela.UseSize`, where the classes are not enough (the tables' columns) | `page.go`, `shell.go`, `orders.go`, `tasks.go`, `theme.go` |
| Shortcuts | Ctrl+K for the palette and Ctrl+1, 2, 3 for the views | `state.go` |

`img/gen.go` draws the two wallpapers.

## The glass budget

A `backdrop-blur` is computed again for every pixel painted again under it, and
on the CPU that is the largest cost of this page. Tela keeps a blur while what is
under it does not change, so:

1. **Blur only where the backdrop is fixed.** The panes blur the wallpaper, and
   only their content scrolls. A pane at rest costs nothing.
2. **No `backdrop-blur` inside an element that is a layer** (opacity under 1, a
   blend mode, a filter, an animated transform): it turns off parallel drawing of
   the frame. Menus, tooltips and toasts use a nearly opaque fill instead.
3. **No fade over the whole window.** A fading scrim repaints everything on each
   of its frames, so the scrims appear at once.
4. **No transition on what a drag crosses.** Cards and columns change at once
   under the pointer, so a drag stays cheap.
5. **A `kit.Table` without `RowHeight` builds every row.** The overview shows 30
   orders and the orders view all 240.

## Test and measure

```sh
CGO_ENABLED=0 go test ./examples/dashboard
TELA_UPDATE=1 CGO_ENABLED=0 go test -run 'Golden|Aria' ./examples/dashboard         # rewrite the goldens
TELA_PERF=1 CGO_ENABLED=0 go test -run TestSession -v ./examples/dashboard          # frame times of a scripted session
CGO_ENABLED=0 go test -run xxx -bench Session -benchtime 1x ./examples/dashboard
```

The tests also check that every frame equals a full rendering
(`damage_test.go`) and that the page goes idle (`idle_test.go`).
