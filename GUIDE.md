<div dir="rtl">

# راهنمای PocketGo

معرفی پروژه در [README.md](README.md) است و آنچه هست و نیست در [ROADMAP.md](ROADMAP.md).

## امتحان کردن

1. روی `start.bat` دوبار کلیک کنید.
2. در بازی یک سرور با آدرس `127.0.0.1` و پورت `19134` اضافه کنید. از گوشی، به‌جای آن آدرسِ این کامپیوتر در شبکه را بزنید.
3. برای اپراتور شدن، در پنجره‌ی سرور بنویسید `op اسم‌شما`. بعد در بازی مثلاً `/give اسم‌شما diamond 10` یا `/effect اسم‌شما speed 60 1` کار می‌کند. با `/summon zombie`، `/summon npc اسم`، `/summon text متن` و `/summon xp 50` همان‌جا که ایستاده‌اید موجود می‌سازید و با `/clearentities npcs` (یا `mobs`، `texts`، `items`، `all`) پاکشان می‌کنید.
4. برای خاموش کردن بنویسید `stop`. پنجره را با ضربدر نبندید، چون تغییرهای چند دقیقه‌ی آخر ذخیره نمی‌شود.

مپ‌های خودتان را در `run/worlds` بگذارید؛ با `/world tp اسم` به آن‌ها می‌روید.

دنیای تازه: `/world create زمین normal` زمین معمولی می‌سازد و به‌جای `normal` می‌شود `flat`، `void` یا `nether` هم نوشت. بعد با `/world tp زمین` بروید (اسم را انگلیسی بنویسید).

رشد گیاه، پخش شدن چمن و خشک شدن زمین کشاورزی **پیش‌فرض خاموش است**، چون مزرعه‌های بدون آبِ مپ‌های ساخته‌شده به خاک تبدیل می‌شوند. برای امتحان `/world grow اسم‌دنیا on` را بزنید. برای همیشه، اسم دنیا را در `server.yml` در `chunk-ticking` جلوی `worlds` بگذارید. پودر استخوان همیشه کار می‌کند.

> مپی که این سرور ذخیره کند شاید دیگر در سافت‌ور قبلی‌تان باز نشود. همیشه با **کپی** مپ کار کنید.

## پوشه‌ی سرور (`run`)

| فایل | کارش |
|---|---|
| `server.properties` | تنظیمات اصلی، با همان نام‌های PocketMine |
| `server.yml` | دنیاهای دیگر، پراکسی، فشرده‌سازی، ذخیره‌ی خودکار، رشد گیاه (`chunk-ticking`) |
| `worlds/` | مپ‌ها (همان فرمت LevelDB) |
| `players/` | بازیکن‌ها، با همان فرمت PocketMine |
| `resource_packs/` | پک‌ها؛ پک رمزدار با `Pack.zip.key` کنارش |
| `plugin_data/` | فایل‌های پلاگین‌ها |
| `ops.txt`، `white-list.txt`، `bans.json` | اپراتورها، لیست سفید، بن‌ها |

پشت WaterdogPE: در `server.properties` مقدار `xbox-auth=off` و در `server.yml` مقدار `proxies: [آدرس پراکسی]` را بگذارید.
در این حالت پورت سرور نباید از بیرون باز باشد، وگرنه هر کسی می‌تواند با اسم دیگری وارد شود.

## NetherNet (روش جدید اتصال)

بازی‌های تازه اول این روش را امتحان می‌کنند و اگر جوابی نگیرند با روش قبلی (RakNet) وارد می‌شوند. **پیش‌فرض خاموش است** و پشت پراکسی لازم نیست. اگر روشنش کنید، WaterdogPE جدید خودش با همین روش به سرور وصل می‌شود؛ در این حالت هم هیچ‌کدام از پورت‌های سرور نباید از بیرون باز باشد.

برای روشن کردن، این را در `server.yml` بگذارید (اگر `transports` از قبل هست، همان را عوض کنید) و سرور را دوباره اجرا کنید:

</div>

```yaml
transports: [raknet, nethernet]
```

<div dir="rtl">

- دو پورت می‌خواهد: **TCP** با همان شماره‌ی `server-port`، و یک پورت **UDP** که اگر چیزی ننویسید شماره‌ی بعد از `server-port` است. هر دو باید در هاست باز باشند.
- کلید سرور در `nethernet.key` ساخته می‌شود. آن را پاک نکنید و به کسی ندهید؛ بازی سرور را با آن می‌شناسد.
- بدون گواهی HTTPS شاید بازی بار اول بپرسد که به این سرور اعتماد دارید یا نه. گواهی را می‌شود در `nethernet` جلوی `certificate` و `key` گذاشت.
- اگر سرور پشت روتر است، آی‌پی عمومی را در `addresses` بنویسید.

## نوشتن پلاگین

هر پلاگین یک پوشه در `plugins/local/` است. `start.bat` خودش پیدایش می‌کند و همراه سرور می‌سازد؛ بدون آن، قبل از `go build` بزنید `go run ./tools/plugins`. این پوشه در git پروژه نمی‌رود، پس با آپدیت PocketGo دست نمی‌خورد و می‌تواند ریپازیتوری جدای خودش را داشته باشد. نمونه‌ی کامل: [plugins/welcome/welcome.go](plugins/welcome/welcome.go).

</div>

```go
func init() {
	server.Register(server.Plugin{Name: "Hello", Version: "1.0.0", Enable: func(ctx *server.Context) error {
		server.On(ctx, server.Normal, func(e *server.PlayerJoinEvent) { e.Player.SendMessage("Hello!") })
		ctx.AddCommand(server.Command{Name: "hi", Run: func(by server.CommandSender, args []string) error {
			by.SendMessage("Hi " + by.Name())
			return nil
		}})
		ctx.Every(20*60, func() { ctx.Server.Broadcast("One minute has passed") })
		return nil
	}})
}
```

<div dir="rtl">

| در PHP | اینجا |
|---|---|
| `PluginBase::onEnable` | `Plugin.Enable` |
| `Listener` و `@priority` | `server.On(ctx, server.High, func(e *server.…Event) {…})` |
| `$event->cancel()` | `e.Cancel()` |
| `scheduleRepeatingTask`، `scheduleDelayedTask` | برای بازیکن یا دنیا `ctx.EveryFor(p, 20, …)`، `ctx.LaterFor(w, 20, …)`؛ برای کل سرور `ctx.Every`، `ctx.Later` |
| `AsyncTask` | `server.Async(ctx, کارِ کند, نتیجه)` |
| `Config` | `ctx.Config("config.yml", پیش‌فرض, &متغیر)` |
| `$player->getInventory()`، `getArmorInventory()` | `p.Inventory()`، `p.Armor()`، `p.OffHand()`، `p.EnderChest()` |
| `VanillaItems::DIAMOND()->setCount(5)` | `item.Must("diamond", 5)` |
| `$inventory->addItem()`، `removeItem()` | `inv.Add(…)`، `inv.Remove(…)`؛ هرچه جا نشد یا نبود برمی‌گردد |
| `$world->dropItem()` | `w.DropItem(pos, stack, nil)` |
| `BlockPlaceEvent`، `BlockBreakEvent::setDrops()` | `server.BlockPlaceEvent`، `server.BlockBreakEvent` و `e.Drops` |
| `$world->getTile($pos)->getInventory()` | `w.Container(pos)` |
| `$player->setHealth()`، `heal()`، `attack()` | `p.SetHealth(20)`، `p.Heal(4, server.HealCustom)`، `p.Damage(4, server.ByCustom)` |
| `EntityDamageEvent`، `EntityDamageByEntityEvent` | `server.PlayerDamageEvent`؛ زننده در `e.Attacker` (یا `nil`) و مقدار نهایی `e.Final()` |
| `PlayerDeathEvent`، `PlayerRespawnEvent` | `server.PlayerDeathEvent` با `e.Drops` و `e.KeepInventory`، و `server.PlayerRespawnEvent` با `e.To` |
| `$player->getEffects()->add()` | `p.AddEffect(effect.Effect{Type: effect.Speed, Duration: 200, Amplifier: 1})` |
| `getHungerManager()`، `getXpManager()` | `p.SetHunger(20)`، `p.SetLevel(5)`، `p.AddXP(30)` |
| `$world->setBlock()`، `getBlock()` | `w.SetBlock(pos, block.Of("stone"))`، `w.Block(pos)` |
| `SimpleForm`، `ModalForm`، `CustomForm` | `server.Menu`، `server.Dialog`، `server.CustomForm` |
| `EntityTeleportEvent` به دنیای دیگر | `server.PlayerChangeWorldEvent` با `e.From` و `e.To` |
| باس‌بار | `p.SendBossBar(server.BossBar{Text: "…", Full: 0.5, Color: server.BarRed})`، `p.RemoveBossBar()` |
| مخفی کردن بخش‌های صفحه | `p.HideHUD(server.HUDFood)`، `p.ShowHUD()` |
| قفل حرکت، دوربین، پرش | `p.LockInput(server.LockWalking, server.LockCamera)`، و بدون ورودی برای باز کردن |
| مختصات، برگشت بدون صفحه‌ی مرگ | `p.ShowCoordinates(true)`، `p.InstantRespawn(true)` |
| اسم بالای سر، فقط برای یک بیننده | `p.ViewPlayer(o, server.View{NameTag: "§aدوست"})` |
| `resetItemCooldown()`، `hasItemCooldown()` | `p.SetCooldown("minecraft:golden_apple", 100)`، `p.Cooldown(…)` |
| `$world->addParticle()`، `addSound()` | `w.Particle(pos, "minecraft:heart_particle")`، `w.PlaySound(pos, "random.levelup", 1, 1)` |
| NPC (`Human`) | `n := w.SpawnNPC(loc, "§aفروشگاه", skin)`، `n.OnClick = func(p *server.Player) {…}`، `n.Watches = 8` (نگاه کردن به بازیکن)، `n.Keep()` (ذخیره در مپ) |
| اسکین | `p.Skin()`، `server.LoadSkin("skin.png")`، `server.NewSkin(…)` |
| متن شناور (`FloatingTextParticle`) | `t := w.SpawnText(pos, "خط ۱\nخط ۲")`، `t.SetText(…)`، متن جدا برای یک نفر: `p.ViewEntity(t, server.View{NameTag: "…"})` |
| موب | `m := w.SpawnMob("zombie", loc)`، `m.SetMaxHealth(100)`، `m.Drops`، `m.XP` |
| `$world->getEntities()`، `getNearbyEntities()` | `w.Entities()`، `w.EntitiesNear(pos, 10)` |
| `$world->dropExperience()` | `w.DropXP(pos, 30)` |
| تیر و پرتابی | `w.Launch(server.ArrowProjectile, p, pos, motion, stack)`، `server.PlayerShootBowEvent`، `server.ProjectileHitEvent` |
| `PlayerEntityInteractEvent`، ضربه به موجودات | `server.PlayerClickEntityEvent`، `server.MobDamageEvent`، `server.MobDeathEvent` |
| `getCraftingManager()->registerShapedRecipe()` | `s.AddRecipe(&item.Recipe{Station: item.CraftingTable, Width: 2, Input: …, Output: …})`، `s.RemoveRecipes(…)`؛ بازیکن‌های داخل بازی هم همان لحظه می‌بینند |
| `CraftItemEvent`، `FurnaceSmeltEvent`، `FurnaceBurnEvent`، `BrewItemEvent` | با همان نام‌ها در `server` |
| `PlayerUseAnvilEvent`، `PlayerEnchantingOptionsRequestEvent` | `server.PlayerUseAnvilEvent`، `server.PlayerEnchantOptionsEvent` |
| انفجار (`Explosion`)، TNT | `w.Explode(pos, 4, true)` (آخری: بلاک‌ها هم خراب شوند)، `w.SpawnTNT(pos, 80)`، `server.EntityPreExplodeEvent`، `server.ExplodeEvent` با `e.Blocks` |
| `BlockGrowEvent`، `StructureGrowEvent`، `BlockSpreadEvent`، `BlockFormEvent`، `BlockMeltEvent`، `LeavesDecayEvent`، `BlockBurnEvent` | با همان نام‌ها در `server` |
| `$world->scheduleDelayedBlockUpdate()` | `w.Schedule(pos, 20)` |
| `getFullLightAt()`، `getBlockLightAt()` | `w.Light(pos)`، `w.BlockLight(pos)`، `w.SkyLight(pos)` |
| شن در حال افتادن (`FallingBlock`) | `w.SpawnFallingBlock(pos, block.Of("sand"))` |
| `chunk-ticking` در `pocketmine.yml` | همان در `server.yml`، برای هر دنیا جدا؛ در پلاگین `w.NothingGrows = false` |
| مپی که تغییرش ذخیره نشود | `w.SetReadOnly(true)` یا `read-only-worlds` در `server.yml` |

### چند هسته‌ای: کد کجا اجرا می‌شود

هر دنیا حلقه‌ی خودش را دارد و دنیاها هم‌زمان روی هسته‌های مختلف CPU اجرا می‌شوند. خود سرور هم یک حلقه دارد.

- رویداد یک بازیکن، دستورهایش و جواب فرم‌هایش در حلقه‌ی دنیای همان بازیکن اجرا می‌شود. آنجا آن بازیکن، آن دنیا و بازیکن‌های همان دنیا را راحت استفاده کنید.
- برای بازیکن یا دنیای **دیگر** از `p.Do(func() {…})` یا `w.Do(func() {…})` استفاده کنید. کار کمی بعد در حلقه‌ی درست اجرا می‌شود.
- `SendMessage`، فرم، تایتل، اسکوربورد و باس‌بار از همه‌جا کار می‌کنند.
- `ctx.Every`، `ctx.Later`، `Enable` و نتیجه‌ی `server.Async` در حلقه‌ی سرور اجرا می‌شوند. برای کار با بازیکن `ctx.EveryFor` و `ctx.LaterFor` هست که با رفتن بازیکن خودش تمام می‌شود.
- `p.Teleport` به دنیای دیگر بعد از تمام شدن همان کار انجام می‌شود. برای ادامه در دنیای جدید: `p.TeleportThen(to, func() {…})`.
- رویدادهای دو دنیا ممکن است هم‌زمان اجرا شوند. پس متغیری که پلاگین بین همه مشترک دارد (مثلاً یک `map`) باید `sync.Mutex` داشته باشد.
- کار کند (دیتابیس، وب) باید در `server.Async` باشد.

## برای توسعه‌دهنده

- `protocol/*_gen.go` با `tools/protogen` از BedrockProtocol نتر‌گیمز ساخته می‌شود؛ دستی تغییرش ندهید. `gamedata/gamedata.zip` با `tools/gamedata`.
- تست‌ها: `go test ./...` و برای مپ‌های واقعی `MAPS=<پوشه‌ی کپی مپ‌ها> go test ./world`.
- `go test ./server` با ده‌ها هزار درخواست تصادفی هم بررسی می‌کند که بازیکن نتواند از هیچ آیتم بسازد.
- `tools/bot` با `-items` اینونتوری را هم امتحان می‌کند؛ بات‌ها باید در `ops.txt` باشند.
- `tools/bot` با `-blocks -stay 22s` در یک دنیای flat بلاک می‌گذارد، می‌شکند و صندوق و در را امتحان می‌کند.
- `tools/bot` با `-fight -stay 26s` در یک دنیای flat دو بات از هر نسخه را به جان هم می‌اندازد: ضربه، مرگ، برگشت، افتادن، افکت و غذا.
- `tools/bot` با `-craft -stay 26s` در یک دنیای flat کرفت می‌کند، آهن ذوب می‌کند و سندان، میز انچنت و میز آهنگری را امتحان می‌کند.
- `tools/bot` با `-world -stay 20s` در یک دنیای flat آب، گلدان، قاب آیتم، پودر استخوان، افتادن شن و TNT را امتحان می‌کند.
- `tools/bot` با `-nethernet` به‌جای RakNet با NetherNet وارد می‌شود و با همه‌ی تست‌های دیگر کار می‌کند؛ سرور باید `xbox-auth=off` باشد.
- `tools/bot` با `-tour home,a,b -copies 10` بات‌ها را هر دو ثانیه به دنیای دیگری می‌فرستد. از پشت پراکسی، `-fight` به `-foe 1.21.50` نیاز دارد.
- تست‌های `server` هر استفاده‌ی اشتباه از بازیکن یا دنیا در حلقه‌ی دیگر را پیدا می‌کنند.
- `tools/bot` با ۲۵ نسخه‌ی بازی وارد سرور می‌شود و نقشه، حرکت، چت، دستور و فرم را بررسی می‌کند. نسخه‌ی ۱.۲۰.۶۰ در آن خطا می‌دهد، چون کتابخانه‌ی خودِ بات شماره‌ی نوع‌های دستور را برای این نسخه اشتباه دارد.

</div>
