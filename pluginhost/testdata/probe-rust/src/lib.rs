//! A plugin for tests. probe-go does the same in Go, and both must have the same results.

use corelight::*;
use std::cell::Cell;
use std::rc::Rc;

const OWN: &str = "probe-rust";

struct Probe {
    loaded: Cell<bool>,
}

corelight::plugin!(Probe { loaded: Cell::new(false) });

thread_local!(static RUNS: Cell<u64> = const { Cell::new(0) });

impl Plugin for Probe {
    fn load(&self) -> Result {
        self.loaded.set(true);
        let icon = Server::read_file("icon.png")?.unwrap_or_default();
        let gem = CustomItem {
            name: format!("{OWN}:gem"),
            title: "Gem".into(),
            texture: Texture { name: format!("{OWN}_gem"), image: icon.clone() },
            max: 16,
            ..Default::default()
        };
        Server::register_item(&gem)?;
        if Server::register_item(&CustomItem { name: "no prefix".into(), ..Default::default() }).is_ok() {
            bail!("a wrong item was taken");
        }
        Server::register_block(&CustomBlock {
            name: format!("{OWN}:ore"),
            title: "Ore".into(),
            texture: Texture { name: format!("{OWN}_ore"), image: icon },
            hardness: 3.0,
            tool: ToolKind::Pickaxe,
            drops: vec![CustomDrop { item: format!("{OWN}:gem"), min: 2, max: 2 }],
            ..Default::default()
        })
    }

    fn enable(&self) -> Result {
        if !self.loaded.get() || Server::unix_ms()? < 1_700_000_000_000 {
            bail!("the plugin has forgotten that it was loaded, or the clock is wrong");
        }
        Server::provide("echo", |from, data| {
            if data == b"back" {
                let b = Server::call(&from, "echo", b"again")?;
                return Ok(format!("{} <nil>", String::from_utf8_lossy(&b)).into_bytes());
            }
            Ok(format!("{from} says {}", String::from_utf8_lossy(&data)).into_bytes())
        })?;
        on_player_chat(|e| {
            if e.message.starts_with(OWN) {
                if e.message.ends_with("cancel") {
                    e.cancel();
                } else {
                    e.message.push('!');
                    e.format = "<{name}> {message}".into();
                }
            }
            Ok(())
        })?;
        on_block_break_at(Listen { priority: Priority::High, ..Default::default() }, |e| {
            if e.block.name()? == format!("{OWN}:ore") {
                e.xp = 7;
                e.drops.push(item("minecraft:apple", 3)?);
            }
            Ok(())
        })?;
        let what = Param { name: "what".into(), kind: ParamKind::Text, ..Default::default() };
        let command = Command { name: OWN.into(), params: vec![ParamList { params: vec![what] }], ..Default::default() };
        Server::add_command(&command, |sender, args| match sender.player() {
            Some(p) => probe(p, &args[0]),
            None => Err(Error::usage()),
        })
    }

    fn disable(&self) -> Result {
        log!("disabled");
        Ok(())
    }
}

fn item(name: &str, count: i64) -> Result<Item> {
    Server::item(name, count)?.ok_or_else(|| Error::new(format!("no item {name}")))
}

fn block(text: &str) -> Result<Block> {
    Server::block(text)?.ok_or_else(|| Error::new(format!("no block {text}")))
}

fn text<T>(r: Result<T>) -> String {
    r.map_or_else(|e| e.to_string(), |_| "fine".into())
}

fn probe(p: Player, what: &str) -> Result {
    macro_rules! say {
        ($($t:tt)*) => { p.message(&format!($($t)*))? };
    }
    match what {
        "item" => {
            let mut i = item("diamond_sword", 1)?;
            i.custom_name = "Blade".into();
            i.lore = vec!["one".into(), "two".into()];
            i.damage = 5;
            i.unbreakable = true;
            i.enchantments.push(Enchantment { id: Server::enchantment("sharpness")?.unwrap(), level: 3 });
            let i = i.with_tag("owner", &p.name()?);
            let inv = p.inventory()?;
            inv.set(3, &i)?;
            let got = inv.get(3)?;
            let owner = got.tag("owner").unwrap_or_default();
            say!("{} {} {} {} {} {} {} {} {}", got.name, got.count, got.custom_name, got.lore.join("+"), got.damage, got.unbreakable, got.enchantments[0].level, owner, got.data.len());
            let info = Server::item_info(&got)?;
            say!("{} {} {} {}", info.title, info.durability, info.attack_damage, info.tool.0);
            let gem = format!("{OWN}:gem");
            let rest = inv.add(&[item(&gem, 20)?])?;
            say!("{} {} {}", rest.len(), inv.count(&item(&gem, 1)?)?, inv.size()?);
            say!("{} {}", Server::item("no_such_thing", 1)?.is_some(), inv.get(30)?.is_empty());
        }
        "block" => {
            let b = block("oak_log[pillar_axis=x]")?;
            let up = b.with("pillar_axis", "y")?;
            let no = b.with("pillar_axis", "q")?.is_some();
            let ok = up.is_some();
            let up = up.unwrap();
            say!("{} {} {} {ok} {no} {}", b.state()?, b.property("pillar_axis")?.unwrap(), up.state()?, b.is(up)?);
            let (w, at) = (p.world()?, p.location()?.pos.block().offset(1, 0, 0));
            let above = at.offset(0, 1, 0);
            w.set_block(at, b)?;
            w.set_blocks(&[BlockChange { pos: above, block: block(&format!("{OWN}:ore"))? }])?;
            say!("{} {} {}", w.block(at)?.state()?, w.block(above)?.name()?, w.block(above)?.hardness()?);
            let mut from = at.middle();
            from.y += 5.0;
            let hit = w.ray(from, at.middle())?;
            say!("{} {} {}", hit.is_some(), hit.as_ref().unwrap().pos == above, hit.as_ref().unwrap().face.0);
        }
        "far" => p.world()?.set_block(BlockPos { x: 1 << 20, y: 0, z: 0 }, block("stone")?)?,
        "tasks" => {
            let n = Rc::new(Cell::new(0));
            let task = Rc::new(Cell::new(None::<Task>));
            let (n2, task2) = (n.clone(), task.clone());
            task.set(Some(p.every(1, move || {
                n2.set(n2.get() + 1);
                if n2.get() == 3 {
                    task2.get().unwrap().cancel()?;
                    p.message(&format!("ticked {}", n2.get()))?;
                }
                Ok(())
            })?));
            p.later(8, move || p.message(&format!("still {}", n.get())))?;
        }
        "files" => {
            let before = Server::read_file("data/a.txt")?.is_some();
            let wrote = Server::write_file("data/a.txt", b"hello");
            let b = Server::read_file("data/a.txt")?;
            let list = Server::list_files("data")?;
            say!("{before} {} {} {} {}", text(wrote), String::from_utf8_lossy(b.as_deref().unwrap_or_default()), b.is_some(), list.join(","));
            say!("{}", text(Server::write_file("../other/a.txt", b"")));
            let deleted = Server::delete_file("data/a.txt");
            say!("{} {} {}", text(deleted), Server::read_file("data/a.txt")?.is_some(), Server::list_files("data")?.len());
        }
        "form" => {
            let fields = [
                FormField::label("label"),
                FormField::input("name", "hint", ""),
                FormField::toggle("on", false),
                FormField::slider("size", 0.0, 10.0, 1.0, 5.0),
                FormField::dropdown("color", &["red", "blue"], 0),
            ];
            p.send_form("Form", &fields, |p, a| match a {
                None => p.message("closed"),
                Some(a) => {
                    let f = &a.fields;
                    p.message(&format!("{} {} {} {} {}", f.len(), f[1].text, f[2].on, f[3].number, f[4].option))
                }
            })?;
        }
        "buttons" => {
            let buttons = [
                FormButton { text: "a".into(), ..Default::default() },
                FormButton { text: "b".into(), image: "textures/items/apple".into() },
            ];
            p.send_menu("Menu", "text", &buttons, |p, n| p.message(&format!("button {n}")))?;
        }
        "chest" => {
            let m = Server::new_menu("Chest", 27, |_| Ok(false), |p| p.message("chest closed"))?;
            m.set(4, &item("apple", 2)?)?;
            say!("{} {} {}", p.open_menu(m)?, m.get(4)?.count, m.viewers()?.len());
            p.close_window()?;
            say!("{}", text(Server::new_menu("Chest", 28, |_| Ok(false), |_| Ok(()))));
        }
        "entities" => {
            let (w, at) = (p.world()?, p.location()?);
            let e = w.drop_item(at.pos, &item("apple", 2)?)?.unwrap();
            say!("{} {} {}", e.kind()?, e.item()?.unwrap().count, e.removed()?);
            let n = w.spawn_npc(at, "Bob", |_| Ok(()))?;
            n.set_equipment(&item("stone", 1)?, &Item::default(), &[])?;
            n.look_at(at.pos)?;
            let m = w.spawn_mob("pig", at)?;
            let ok = m.is_some();
            let m = m.unwrap();
            say!("{} {ok} {} {}", n.name_tag()?, m.health()?, m.damage(3.0, DamageCause::Fire)?);
            say!("{} {}", m.health()?, n.owner()?.is_some());
            for e in [e, n, m] {
                e.remove()?;
            }
            say!("{} {}", w.entity(n.id()?)?.is_some(), m.removed()?);
        }
        "player" => {
            p.set_health(11.5)?;
            p.set_level(4)?;
            p.add_effect(&Effect { kind: Server::effect("speed")?.unwrap(), ticks: 200, amplifier: 1, ..Default::default() })?;
            p.set_game_mode(GameMode::Creative)?;
            p.title("t", "s", 1, 2, 3)?;
            p.sidebar("side", &["a", "b"])?;
            p.boss_bar("bar", 0.5, BarColor::Red)?;
            p.hide_hud(&[Hud::Health])?;
            p.lock_input(&[InputLock::Jumping])?;
            let e = &p.effects()?[0];
            say!("{} {} {} {} {} {} {}", p.health()?, p.level()?, e.amplifier, e.ticks, p.game_mode()?.0, p.has_permission("probe.everyone")?, p.has_permission("probe.nobody")?);
            let found = Server::player(&p.name()?.to_uppercase())?;
            say!("{} {} {} {}", found.is_some(), found == Some(p), Server::player("nobody")?.is_some(), p.online()?);
        }
        "events" => {
            p.chat(&format!("{OWN} hey"))?;
            p.chat(&format!("{OWN} cancel"))?;
        }
        "call" => {
            let other = "probe-go";
            let b = Server::call(other, "echo", b"hi")?;
            say!("{} fine", String::from_utf8_lossy(&b));
            let b = Server::call(other, "echo", b"back")?;
            say!("{} fine", String::from_utf8_lossy(&b));
            say!("{}", text(Server::call(other, "nothing", b"")).replace(other, "other"));
        }
        "fail" => bail!("a mistake"),
        "wrong" => {
            let inv = p.inventory()?;
            p.later(1, move || p.message(&format!("not {}", inv.size()?)))?;
        }
        "panic" => panic!("on purpose"),
        "loop" => loop {
            RUNS.set(RUNS.get() + 1);
            std::hint::black_box(());
        },
        "exit" => std::process::abort(),
        "runs" => {
            RUNS.set(RUNS.get() + 1);
            say!("run {}", RUNS.get());
        }
        _ => return Err(Error::usage()),
    }
    Ok(())
}
