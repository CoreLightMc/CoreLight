# ABI

[Plugin API guide](guide.md)

This page is for people who write an SDK for another language. The definition of all functions, events and types is [`pluginapi/v1.api`](../../pluginapi/v1.api); the SDKs in [`sdk`](../../sdk) are generated from it by `tools/sdkgen` and are the best example.

## The module

A plugin is a WebAssembly module (core specification 2.0, without threads and SIMD being needed) that exports:

| Export | Type | |
|---|---|---|
| `memory` | | |
| `corelight_v1_buffer` | `(size i32) -> i32` | Returns the address of a buffer with room for `size` bytes. It has to stay good until the next call of it. |
| `corelight_v1_dispatch` | `(kind i32, id i32, length i32) -> i64` | Does something. The message is in the buffer. The result is the address of the answer, shifted left by 32, plus its length; 0 is an empty answer. The answer must stay until the next call. |
| `_initialize` | `() -> ()` | optional; called once before anything else |

The kinds are: 0 load, 1 enable, 2 disable, 3 run the callback `id`, 4 forget the callback `id` because it won't be called any more. The answer of 0, 1 and 2 is an error (below); that of 4 is ignored.

It may import functions of the module `corelight_v1`, and those of `wasi_snapshot_preview1`, of which only the clock, random numbers and output to the log do something. A module that imports anything else isn't loaded.

The manifest is in the custom section `corelight:manifest`, unless there's a `plugin.yml` next to the module.

## Calling the server

Functions of the server have the names in the definition, such as `server_tick`, `player_message` or `world_set_block`, and all have the same type:

```
(arguments i32, length i32, result i32, room i32) -> i32
```

The arguments are written one after the other at `arguments`. The server writes the results to `result`, where there are `room` bytes, and returns:

| Returned | Meaning |
|---|---|
| n ≥ 0 | n bytes of results |
| n < 0 | an error; its text has −n − 1 bytes |

If the results or the text are longer than `room`, nothing was written. Then `corelight_v1.result(address i32, length i32)`, which returns nothing, fetches them. It has to be the next call.

## Values

Everything is little endian, without padding.

| Type | Written as |
|---|---|
| `bool` | one byte, 0 or 1 |
| `int`, enums | 8 bytes, signed |
| `float` | 8 bytes; NaN and infinite numbers are refused |
| `string`, `bytes` | length in 4 bytes, then the content; strings are UTF-8 |
| `[]T` | number of elements in 4 bytes, then the elements |
| `T?` | one byte, 0 or 1, then the value if it's 1 |
| handles, `Block` | 8 bytes; 0 is none |
| `fixed` types, such as `Vec3` | their fields one after the other |
| `record` types | length of what follows in 4 bytes, then the fields. Skip what is left over: it's from a newer version. If it ends early, the fields that are missing have their zero value. |
| functions | 8 bytes with a number that the plugin chooses, which is the `id` of the callback; not 0 |
| an error | one byte, 0 or 1; if it's 1, a `string` with the reason follows |

## Callbacks

The message has the arguments of the function, the answer its results. A function that can fail answers with an error first.

The message of an event is one byte that tells whether it's cancelled, if it can be, and then its fields. The answer has the same byte and then only the fields that can be changed, all of them. An empty answer changes nothing.

The server can call the plugin while the plugin calls the server, for example when setting a block causes an event that the plugin listens to. So read the message out of the buffer before calling anything.
