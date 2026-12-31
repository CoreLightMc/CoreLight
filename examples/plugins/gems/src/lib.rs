//! Gems adds an item and a block to the game, and a trader at the spawn who takes gems. It shows custom content, events, NPCs,
//! forms, and how to call another plugin that may not be there.

use corelight::*;

const GEM: &str = "gems:sapphire";
const ORE: &str = "gems:sapphire_ore";

struct Gems;

corelight::plugin!(Gems);

impl Plugin for Gems {
    fn load(&self) -> Result {
        Server::register_item(&CustomItem {
            name: GEM.into(),
            title: "Sapphire".into(),
            texture: Texture { name: "gems_sapphire".into(), image: include_bytes!("gem.png").to_vec() },
            ..Default::default()
        })?;
        Server::register_block(&CustomBlock {
            name: ORE.into(),
            title: "Sapphire Ore".into(),
            texture: Texture { name: "gems_sapphire_ore".into(), image: include_bytes!("ore.png").to_vec() },
            hardness: 3.0,
            tool: ToolKind::Pickaxe,
            level: ToolLevel::Iron,
            drops: vec![CustomDrop { item: GEM.into(), min: 1, max: 2 }],
            sound: "stone".into(),
            ..Default::default()
        })
    }

    fn enable(&self) -> Result {
        on_block_break(|e| {
            if e.block.name()? == ORE && !e.drops.is_empty() {
                e.xp += 5;
                e.world.particle(e.pos.middle(), "minecraft:villager_happy")?;
            }
            Ok(())
        })?;
        let world = Server::default_world()?;
        // Everything in a world has to be done where the world is.
        world.run(move || {
            let trader = world.spawn_npc(world.safe_spawn()?, "§bTrader", trade)?;
            trader.set_equipment(&gems(1)?, &Item::default(), &[])?;
            trader.set_watch_range(8.0)
        })?;
        Ok(())
    }
}

fn gems(count: i64) -> Result<Item> {
    Server::item(GEM, count)?.ok_or_else(|| Error::new("the gem is missing"))
}

fn trade(player: Player) -> Result {
    let have = player.inventory()?.count(&gems(1)?)?;
    let buttons = [
        FormButton { text: "8 emeralds for 1 sapphire".into(), image: "textures/items/emerald".into() },
        FormButton { text: "The kit Miner for 4 sapphires".into(), ..Default::default() },
    ];
    player.send_menu("Trader", &format!("You have {have} sapphires."), &buttons, |player, button| match button {
        0 => {
            if pay(player, 1)? {
                player.give(&[Server::item("emerald", 8)?.unwrap_or_default()])?;
            }
            Ok(())
        }
        1 => {
            if !Server::plugins()?.iter().any(|p| p == "kits") {
                return player.message("§cThere are no kits on this server.");
            }
            if pay(player, 4)? {
                let ask = format!("{{\"Player\":\"{}\",\"Kit\":\"Miner\"}}", player.name()?);
                let answer = Server::call("kits", "give", ask.as_bytes())?;
                if answer != b"ok" {
                    player.give(&[gems(4)?])?;
                    bail!("kits says: {}", String::from_utf8_lossy(&answer));
                }
            }
            Ok(())
        }
        _ => Ok(()), // closed
    })
}

/// Takes gems from a player, all or none.
fn pay(player: Player, price: i64) -> Result<bool> {
    let inventory = player.inventory()?;
    let price = gems(price)?;
    if !inventory.contains(&price)? {
        player.message("§cYou don't have enough sapphires.")?;
        return Ok(false);
    }
    inventory.remove(&[price])?;
    Ok(true)
}
