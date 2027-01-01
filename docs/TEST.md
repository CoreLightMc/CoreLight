# Test Plan

Use this checklist to test the server with the **actual game client**. Start at the top and complete each step in order.

- Every step has an ID. If anything differs from the expected result, report its ID with a brief description or screenshot, for example, "4-3: The anvil did not open."
- You do not need to complete every section in one day. Sections are independent, but **complete Section 0 every time**.
- Obtain items from the Creative menu, then switch to Survival for testing.
- If the game crashes or you disconnect from the server, stop at that point and report the step ID.
- If you see `Someone with this name is already playing` when reconnecting afterward, wait a little and try again.

## 0. Setup

1. Enter `stop` in the server console and wait for it to shut down. Then run `start.bat`.
2. Enter the following in the server console (replace `YourName` with your player name):

```
op YourName
```

3. Join the server and enter these commands in chat one at a time:

```
/world create test flat
/world tp test
/world grow test on
/time set day
```

You should be on flat terrain. Switch game modes as needed using these commands:

```
/gamemode creative
/gamemode survival
```

## 1. Blocks

| ID | Action | Expected result |
|---|---|---|
| 1-1 | Place several stone, wood, and glass blocks | They remain where you clicked and do not disappear |
| 1-2 | Place stairs, slabs, logs, and furnaces from all four directions | Their orientation is correct |
| 1-3 | Place fences, walls, and glass panes next to each other | They connect to each other |
| 1-4 | Place a door, trapdoor, and gate, then open and close them several times | They open and close |
| 1-5 | Place a sign, write on it, then click it again | The text persists and can be edited |
| 1-6 | Attach a torch to a wall and break the wall | The torch drops |
| 1-7 | Use an axe on a log, a shovel on grass, and a hoe on dirt | The log is stripped, a dirt path is created, and dirt becomes farmland |

## 2. Breaking and Tools (Survival)

| ID | Action | Expected result |
|---|---|---|
| 2-1 | Break stone by hand and then with an iron pickaxe | By hand, it is very slow and drops nothing; with a pickaxe, it is fast and drops cobblestone |
| 2-2 | Break dirt, wood, and glass | Dirt and wood drop, but glass does not |
| 2-3 | Pick up a dropped item | It appears in your inventory |
| 2-4 | Observe the tool durability bar | It decreases slightly with each block |

## 3. Storage

| ID | Action | Expected result |
|---|---|---|
| 3-1 | Place a chest, put something inside, close and reopen it | The items remain in place |
| 3-2 | Place two chests next to each other | They form a large chest |
| 3-3 | Put something in a shulker box, break it in Survival, and place it again | The contents remain inside |
| 3-4 | Break a full chest in Survival | All items drop onto the ground |
| 3-5 | Open a barrel and an ender chest | They open and store items |

## 4. Crafting and Workstations (Survival)

Use this command to gain experience:

```
/xp 50L @s
```

| ID | Action | Expected result |
|---|---|---|
| 4-1 | Craft planks and a crafting table from wood in your inventory | The items are crafted and materials are consumed |
| 4-2 | Craft several items at a crafting table, first by arranging ingredients and then using the recipe book | Both methods work |
| 4-3 | Rename a sword using an anvil | The name changes and experience is consumed |
| 4-4 | Place an enchanting table with several bookshelves and enchant using lapis lazuli | Three options appear and enchanting works |
| 4-5 | Open a grindstone, stonecutter, loom, and smithing table, and create something at each | The interfaces open and the output is correct |
| 4-6 | Put blaze powder, three water bottles, and nether wart into a brewing stand | Potions are brewed after 20 seconds |

## 5. Additional Features

| ID | Action | Expected result |
|---|---|---|
| 5-1 | Run `/time set night`, place a bed, and click it | You sleep; after 5 seconds it becomes morning and you stand beside the bed |
| 5-2 | After sleeping, move away and run `/kill` | You respawn beside the same bed |
| 5-3 | Click a bed during the day | A message says you can only sleep at night |
| 5-4 | Put three raw iron and coal into a furnace, wait, and collect the iron | You also gain experience |
| 5-5 | Place two damaged iron pickaxes together in a crafting table | They combine into one pickaxe with higher durability |
| 5-6 | Place a shulker box and red dye in a crafting table | It becomes red and retains its contents |
| 5-7 | Write and sign a book and quill | It becomes a written book that can be opened |
| 5-8 | Place the same book and a blank book and quill in a crafting table | You obtain a copy and retain the original |
| 5-9 | Place a multi-page book on a lectern and turn the pages | It opens and pages can be turned |
| 5-10 | Build a 3×3 square of iron blocks, place a beacon in the center, open it, and select Speed with an iron ingot | A beam appears and you gain Speed |
| 5-11 | Place paper, two gunpowder, and one firework star in a crafting table; the star is made from gunpowder and dye | You obtain three rockets |
| 5-12 | Launch a rocket from the ground | It rises and bursts into colors |
| 5-13 | Equip elytra, jump from a high place, and use a rocket in the air | You are propelled forward |
| 5-14 | Hold an empty map and click, then walk around a little | The map shows the terrain and your position |
| 5-15 | At a cartography table, combine a map first with paper and then with an empty map | Paper expands the map; an empty map copies it |
| 5-16 | Place a map in an item frame | The map is displayed on the frame |
| 5-17 | Place water and a sponge beside it, then heat the wet sponge in a furnace | The water is absorbed; the sponge dries in the furnace |
| 5-18 | Fill a cauldron with water, add dye, then click it with a leather helmet | The water becomes colored, then the helmet is dyed |
| 5-19 | Place a painting on a wall and break it | The image is displayed, then drops |
| 5-20 | Use a bell and a note block | They produce sound |
| 5-21 | Click a composter several times with wheat or seeds | It fills and produces bone meal |

## 6. Water, Plants, and Fire

| ID | Action | Expected result |
|---|---|---|
| 6-1 | Place water using a bucket and pick it back up | It spreads and then recedes |
| 6-2 | Pour lava beside water | Stone or obsidian forms |
| 6-3 | Plant a sapling and wheat, then apply bone meal | They grow |
| 6-4 | Plant wheat beside water and wait a few minutes | It grows on its own |
| 6-5 | Place sand in the air | It falls |
| 6-6 | Place TNT away from your builds and ignite it with flint and steel | It flashes, explodes, and damages the terrain |
| 6-7 | Place a flower in a flower pot and a sword in an item frame | Both are visible |

## 7. Health, Food, and Effects (Survival)

| ID | Action | Expected result |
|---|---|---|
| 7-1 | Jump from a high place | You lose health |
| 7-2 | Enter lava or fire | You burn and lose health |
| 7-3 | Die and press the respawn button | Your items drop and you respawn |
| 7-4 | Sprint for a long time and then eat | Your hunger decreases and eating replenishes it |
| 7-5 | Run the commands below | You become faster, then return to normal speed |
| 7-6 | Drink one potion and throw another | Their effects are applied |

```
/effect @s speed 30 2
/effect @s clear
```

## 8. Projectiles and Entities

| ID | Action | Expected result |
|---|---|---|
| 8-1 | Shoot an arrow into a block and pick up the arrow | It sticks to the block and can be collected |
| 8-2 | Throw an ender pearl | You teleport to its destination |
| 8-3 | Run the commands below | A zombie, an NPC resembling you, and floating text appear; the zombie does not walk, which is expected |
| 8-4 | Kill the zombie with a sword | It flashes red, is knocked back, dies, and awards experience |
| 8-5 | Walk around the NPC | Its head follows you |

```
/summon zombie
/summon npc Ali
/summon text Welcome
```

## 9. Two-player Testing

Ask another player to join, preferably using a different game version.

| ID | Action | Expected result |
|---|---|---|
| 9-1 | Observe each other walking, crouching, wearing armor, and holding items | Everything appears correctly and smoothly |
| 9-2 | Hit each other in Survival | You lose health and experience some knockback |
| 9-3 | Have one player place and break blocks while the other watches | Both players see the same result |
| 9-4 | Both open the same chest and have one player remove an item | The item is removed for both players and is not duplicated |
| 9-5 | At night, have only one player sleep, then both | Morning does not arrive with one player asleep, but does with both |

## 10. Worlds and Persistence

| ID | Action | Expected result |
|---|---|---|
| 10-1 | Run the commands below and explore the new world | Mountains, trees, and water appear natural |
| 10-2 | Return to `test` | Your builds remain in place |
| 10-3 | Run `stop`, restart the server, enter `world load test` in the server console, and go to `test` | Everything persists: blocks, chests, maps, paintings, and inventory |

```
/world create land normal
/world tp land
/world tp test
```

## 11. Example Plugins

1. Run `stop`. Copy the `ruby`, `shop`, and `furniture` directories from `examples` into `run/plugins`, then run `start.bat`.
2. Join the server and accept the resource pack. Then run:

```
/give @s example:ruby_ore 5
/give @s example:ruby_lamp 1
/give @s example:ruby_sword 1
/give @s example:ruby_crown 1
/give @s emerald 20
/shop
```

| ID | Action | Expected result |
|---|---|---|
| 11-1 | Inspect the items | They have textures and are not purple and black |
| 11-2 | Place ruby ore and mine it with an iron pickaxe in Survival | Rubies drop |
| 11-3 | Click the lamp | It turns on and off |
| 11-4 | Equip the crown | It is visible on your head |
| 11-5 | Buy something in the shop and attempt to take the menu buttons themselves | The purchase succeeds, but the buttons cannot be taken |
| 11-6 | Run `/furniture` and place the chair, table, and lamp | They have their models, and the front of the chair faces you |
| 11-7 | Right-click the chair and the lamp several times | The cushion changes between red, blue, and green; the lamp turns on and off and lights its surroundings |
| 11-8 | Place the colored window and look through it | It is translucent |
| 11-9 | In Survival, jump on the trampoline from a height | It throws you up again without damage; it does not when you sneak |
| 11-10 | Right-click the present | It disappears and you get a diamond |

## 12. Permissions and Errors

`Friend` is a second player who isn't an operator.

| ID | Action | Expected result |
|---|---|---|
| 12-1 | `Friend` runs `/gamemode creative` | They are told that they don't have the permission |
| 12-2 | Run `/permission give Friend corelight.command.gamemode`; `Friend` repeats it | The command appears in their chat suggestions, and their mode changes |
| 12-3 | Run `/permission take Friend corelight.command.gamemode.other`; `Friend` runs `/gamemode creative YourName` | They may only do it with themselves |
| 12-4 | Restart the server; `Friend` runs `/gamemode survival` | The permission is still there |
| 12-5 | End the server in the task manager or with the kill button of the panel, then start it | The console says at once or at the next start that it was ended from outside, and there is a new file in `crashes` |

## 13. Before Opening to the Public

| ID | Action | Expected result |
|---|---|---|
| 13-1 | Join using a phone and other game versions | Players can join and blocks appear correctly |
| 13-2 | Set `xbox-auth=on` in `server.properties` and join with an Xbox account | You can join with an account; connections without an account are rejected |
| 13-3 | Run the server on a real host | It remains online for several days without problems |

## Known Unimplemented Features (Not Bugs)

Mobs do not walk or attack. Redstone dust, pistons, and hoppers do not function. Crossbows, shields, fishing rods, and spyglasses have not yet been implemented.
