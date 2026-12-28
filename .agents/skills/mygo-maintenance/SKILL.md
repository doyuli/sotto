---
name: mygo-maintenance
description: Maintain Go applications using github.com/egoist/mygo, including UI changes, crash fixes, and dependency upgrades. Apply MyGo-specific lifetime, identity, threading, and testing practices.
---

# MyGo app maintenance

Use the version pinned in this checkout. Set `CGO_ENABLED=0` for Go and MyGo CLI commands. Read the local implementation and its comments for every API you change. For upgrades, also read the pinned migration guide and compare the module and CLI versions.

```sh
export CGO_ENABLED=0
m=$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)
cat "$m/ui/doc.go" "$m/window.go" "$m/ipc.go" "$m/clipboard.go" "$m/modules.go"
cat "$m/docs/ui/migration.md"
bunx mygo version
```

Follow the repository dependency allowlist and platform rules. Leave the framework source untouched. Preserve typed Go and TypeScript bindings in projects that use web frontends.

## Native view ownership

- A native `ui.View` mounts a function once. Build elements inside their parent’s `Children`, branches or rows. A plain conditional reads initial state only. Bind changing text, styles, labels and disabled states to signals, memos or functions. Import style attributes from `github.com/egoist/mygo/style`.
- Use `ui.Show` for conditional branches and `ui.DynamicOn` for changes in structural identity. Keep the scope small enough to preserve editors, focus, scroll and input method composition. For theme changes use palette colors, reusable `style.LightDark` pairs and a reactive `ui.Themed` scope.
- Use `ui.For` with stable item IDs. A changed item under an existing key can recreate its row. Pass IDs and bind mutable fields separately when a stream edits the item. Consider `ui.ForStore` for store-backed rows and a virtual list for large collections.
- An element belongs to its mounted component. Retain it locally or use `.Ref` for focus, scrolling and geometry while it is mounted. Release external subscriptions and cancel jobs with `ui.OnCleanup`. Recheck presentation or request identity when work can outlive a branch.
- Use `FocusBind` with a shared signal and unique nonzero values for related focus targets. The signal expresses desired focus and can wait for a hidden target. Verify actual focus in Tester. Keep the same input and value signal through validation, saving and rollback.

## Events, signals and workers

- The UI thread owns signals, elements and the reactive graph. Call `ui.Current()` while mounting or in UI callbacks. Capture the context before launching a worker, then dispatch through `Context.Post` or `Window.Update`. Both return before the callback runs. Check that the destination is still current, even when the window object still exists.
- Use `Get` in reactive properties, memos and tracked computations. Use `Peek` for a current value in an event handler. Bound inputs write their signals before `OnChange`. Use `ui.Watch` to separate tracked reads from an untracked action. It applies the initial value too.
- Keep I/O and CPU-heavy work off the main thread. Snapshot shared state under the controller lock and release the lock before publishing signals. Preserve task ordering and reject stale results. See `internal/ui/settings/bindings.go` for a controller that survives window closure.
- Prefer native widgets or base widgets for keyboard navigation, accessibility and disabled semantics. Respect IME composition. Use `OnPointer`, `OnKey` and scoped shortcuts for custom interaction. Test press and release across presentation changes.

## Layout and timing

- Read committed `Element.Bounds()` in input callbacks or `ui.AfterFrame`. Subscribe to `Element.Size()` when only dimensions matter. A registered `AfterFrame` runs after each presented frame while its owner lives. It requests no frames on its own.
- Use `ui.OnFrame` for active motion and stop when done. Respect reduced motion. Cancel superseded `Context.After` timers on state changes and cleanup. When relying on the newly committed scroll range, check the ordering of `AfterFrame` and `afterPresent` in the pinned engine.
- Keep draw callbacks free of controller mutation and side effects. Use `Element.Repaint` for changed custom drawing data. On a worker use `ui.RenderDraw` with plain data and its own painter for text shaping. Its default background is opaque. See `internal/ui/snip/marks.go` for pixel-preserving export.

## Verification

- Drive `ui.NewTester` with real input sequences and verify observable actions, focus and selection. Close testers that own subscriptions. Use channels, queue barriers or `testing/synctest` for worker completion, then present a frame to apply posted results.
- `Advance` runs due timers and frames and finishes with an additional 16 ms frame. Check `FrameRequested()` and `NextTimer()` together for idle behavior. Inspect `Untracked()`, `StaticEffects()`, `OwnedWrites()`, `StoreWrites()` and changes in `Stats()` when reviewing reactive updates.
- Run each changed UI case five times in isolation, then `go test ./...`, `bunx mygo vet .` and `git diff --check`. Inspect rendered previews. Separate cross-compilation, symbol loading, native calls and real desktop acceptance as described in `e2e/README.md`. Respect the explicit opt-in for system and desktop tests.
- For a new upgrade, preview `bunx mygo migrate-ui .` first. Review any mechanical edits for component ownership, derived values, asynchronous lifetimes and obsolete platform workarounds. Avoid reapplying bulk rewrites over hand-migrated code.
