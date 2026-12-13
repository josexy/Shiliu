---
name: mygo-maintenance
description: Maintain Go applications using github.com/egoist/mygo, including UI changes, crash fixes, and dependency upgrades. Apply MyGo-specific lifetime, identity, threading, and testing practices.
---

# MyGo app maintenance

Check the app's pinned MyGo version and existing conventions before changing APIs. Locate its source with `go list -m -f '{{.Dir}}' github.com/egoist/mygo`; read `ui/doc.go` and relevant implementation comments. Read `docs/ui/migration.md` only for major-version upgrades, including minor-version bumps while on `0.x` (for example, `0.2.x` to `0.3.x`, or `1.x` to `2.x`). Confirm API availability against the pinned source.

The native UI rules below apply where the app uses package `ui`; preserve a web app's frontend and typed Go/TypeScript bindings.

## Views and identity

- A window mounts its `func()` view once. Create elements inside the view, its children or a reactive branch. Bind changing properties to a signal, a memo or a function that reads signals. A plain read in the view body is a one-time read. Use `Peek` only for intentional snapshots.
- Use `ui.Show` for conditional content, `ui.For` for keyed items, and `ui.DynamicOn` when a structural key changes. Keep dynamic branches small so edits, focus and scroll positions survive unrelated changes.
- Elements live until unmounted. Keep focus references local to the view. Use `.Key(...)` for stable identity and item IDs for virtual lists and grids. MyGo replaces a row if the item changes under its key. Bind progress separately so an update between pointer press and release keeps the same button.

## Input and actions

- Use widget signals and event handlers. This project bridges draft fields to widget signals with `bind` and publishes model edits through `action` in `internal/app/view_state.go`. Keep user callbacks distinct from programmatic changes.
- Use `ui.Watch` for tracked computations with an untracked apply step. Write signals in handlers or the apply step. Use `ui.NewMemo` for derived values. Register cleanup with `ui.OnCleanup`.
- Apply styles from `github.com/egoist/mygo/style`. Use state attributes for hover, pressed, checked, disabled and focus appearance. Preserve keyboard and accessibility behavior by building on native widgets and bases.

## State, work, and rendering

- Obtain `ui.Current()` in views and UI callbacks. Keep elements, parts and window contexts out of workers. Use `Window.Update` or the app's `dispatch` to publish results on the UI thread. Coalesce download notifications and reject outdated asynchronous results. `Invalidate` only repaints.
- Keep slow I/O off the UI thread. Draw callbacks only paint and do not track signals. Bind the data that prepares a drawing or request a repaint when that data changes.

## Verification

- Exercise real input, focus, shortcuts and multiple updates with `ui.NewTester`. Use `Advance` for timers. Check `Untracked`, `OwnedWrites`, `StaticEffects` and `DisposedMemos`. After changing a test fixture directly, publish the change before calling `Frame`.
- Run targeted tests, `go tool mygo vet .` and `CGO_ENABLED=0 go test ./...`. Check races for shared state and compare actual light and dark renders for layout changes. Report platform checks separately from cross-compilation.
- For migrations covered by the pinned CLI, preview `go tool mygo migrate-ui .` before applying `-write`. Review generated edits and TODOs, verify lifecycle and API assumptions against the target source, then rerun tests and vet.
