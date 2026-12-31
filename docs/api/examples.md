# Examples

[Plugin API guide](guide.md)

These plugins are in the folder [`examples/plugins`](../../examples/plugins). The project's tests build them and play with them, so they always fit the present version.

| Plugin | Language | Shows |
|---|---|---|
| [`kits`](../../examples/plugins/kits/main.go) | Go | a command with parameters, a chest menu, settings and data in files, a permission, tasks, a function for other plugins |
| [`gems`](../../examples/plugins/gems/src/lib.rs) | Rust | an item and a block of its own with pictures, an event, an NPC, a menu, paying with items, calling a plugin that may not be there |

Try them by copying the folders into `plugins` of a server that has Go and Rust installed, or build them first with `corelight plugin build`.

The plugins that the tests use, [`probe-go`](../../pluginhost/testdata/probe-go/main.go) and [`probe-rust`](../../pluginhost/testdata/probe-rust/src/lib.rs), do the same in both languages and are good for comparing them. They also have forms, entities, block states and mistakes of all sorts.

## Two plugins together

A plugin offers functions, and others call them. What the bytes mean is up to the two; JSON is a good choice between languages.

```go
corelight.Server.Provide("balance", func(from string, data []byte) []byte {
	return []byte(strconv.Itoa(coins[string(data)]))
})
```

```rust
fn balance(name: &str) -> Result<i64> {
    let answer = Server::call("economy", "balance", name.as_bytes())?;
    Ok(String::from_utf8_lossy(&answer).parse()?)
}
```

Put the other plugin under `depends` in `plugin.yml`, or under `optional` and look for it in `Server.plugins` first.

## Parts of the game that can be turned off

`gameplay.yml` has switches for parts of the game, such as plants that grow. A plugin can look at them and change them for a world:

```go
for _, name := range corelight.Server.GameplayNames() {
	corelight.Logf("%s is on here: %v", name, w.GameplayOn(name))
}
if err := w.SetGameplay("random-ticks", false); err != nil {
	corelight.Log(err)
}
```
