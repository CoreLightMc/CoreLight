# Rust SDK

[Plugin API guide](guide.md) · [Reference](reference.md) · [Events](events.md)

```rust
use corelight::*;
use std::cell::Cell;
use std::rc::Rc;

#[derive(Default)]
struct Hello {
    joins: Rc<Cell<u32>>,
}

impl Plugin for Hello {
    fn enable(&self) -> Result {
        let joins = self.joins.clone();
        on_player_join(move |e| {
            joins.set(joins.get() + 1);
            e.player.message(&format!("You are number {}", joins.get()))
        })
    }

    fn disable(&self) -> Result {
        log!("{} players have joined", self.joins.get());
        Ok(())
    }
}

corelight::plugin!(Hello::default());
```

`load`, `enable` and `disable` can be left out. The value in `plugin!` is made once, when the server loads the plugin.

A plugin runs in one thread, so `Rc` and `Cell` are enough. They are needed because the server can call the plugin while the plugin calls the server. For the same reason, don't hold a `borrow_mut` across a call of the API.

The standard library works, except for what needs the system, such as files, the network and threads. `std::time::SystemTime` and `Instant` panic on this target: use `Server::tick` to measure time, or `Server::unix_ms` for the clock.

## Names

The [reference](reference.md) writes names as they are in Rust. Functions of the server are written `Server::name(...)`, those of a value `player.name()`. Every function returns `Result`, and `T?` is an `Option<T>`:

```rust
fn example() -> Result {
    if let Some(player) = Server::find_player("Ste")? {
        player.set_game_mode(GameMode::Creative)?;
    }
    Ok(())
}
```

Values such as `Command` have `Default`, so you only write what you need: `Command { name: "hi".into(), ..Default::default() }`. `Player`, `World` and the other [handles](guide.md#handles) are `Copy`.

## Events

```rust
fn events() -> Result {
    on_block_break(|e| {
        if e.pos.y < 10 && !e.player.operator()? {
            e.cancel();
            e.player.tip("Not so deep!")?;
        }
        Ok(())
    })?;
    let late = Listen { priority: Priority::High, cancelled: true };
    on_player_join_at(late, |e| {
        e.message = format!("§e{} is here", e.player.name()?);
        Ok(())
    })
}
```

## Commands

```rust
fn commands() -> Result {
    Server::add_permission("example.heal", PermissionDefault::Operators)?;
    let player = Param { name: "player".into(), kind: ParamKind::Player, optional: true, ..Default::default() };
    let heal = Command {
        name: "heal".into(),
        description: "Makes someone healthy".into(),
        usage: "/heal [player]".into(),
        permission: "example.heal".into(),
        params: vec![ParamList { params: vec![player] }],
        ..Default::default()
    };
    Server::add_command(&heal, |sender, args| {
        let player = match args.first() {
            Some(name) => Server::find_player(name)?.ok_or_else(|| Error::new(format!("{name} isn't here")))?,
            None => sender.player().ok_or_else(Error::usage)?,
        };
        player.run(move || player.set_health(player.max_health()?))?; // may be in another world than the sender
        sender.message("Done")
    })
}
```

The sender sees the text of an error, and the usage for `Error::usage()`.

## Tasks

```rust
fn countdown() -> Result {
    let left = Cell::new(5);
    let task = Rc::new(Cell::new(Task::default()));
    let own = task.clone();
    task.set(Server::every(20, move || {
        Server::broadcast(&left.get().to_string())?;
        left.set(left.get() - 1);
        if left.get() == 0 {
            own.get().cancel()?;
        }
        Ok(())
    })?);
    Ok(())
}
```

`player.later`, `player.every`, `world.later` and `world.every` do the same where the player or world is, and end with them. Never wait in a plugin.

## Forms

```rust
fn greet(player: Player) -> Result {
    let fields = [FormField::input("Name", "Steve", ""), FormField::toggle("Loud", true)];
    player.send_form("Greeting", &fields, |player, answers| {
        let Some(answers) = answers else { return Ok(()) }; // closed
        player.message(&format!("Hello, {}", answers.fields[0].text))
    })
}
```

## Errors

Use `?` everywhere; errors of the standard library work too. `bail!("text {x}")` ends with an error of your own. If a handler returns an error, it's written to the log, and the plugin goes on.

A panic, such as from `unwrap` or an index that is too large, can't be caught in WebAssembly built from Rust. It ends the plugin, which is then started again with fresh memory.
