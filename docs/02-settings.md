<div dir="rtl">

# ۲. تنظیمات و دستورها

[فهرست راهنما](../GUIDE.md)

همه‌چیز در پوشه‌ی سرور (`run`) است. بعد از تغییر فایل‌ها سرور را دوباره اجرا کنید.

| فایل یا پوشه | کارش |
|---|---|
| `server.properties` | تنظیمات اصلی |
| `server.yml` | دنیاهای دیگر، پراکسی، دیتابیس، رشد گیاه، فشرده‌سازی |
| `worlds/` | مپ‌ها |
| `players/` | بازیکن‌ها |
| `resource_packs/` | ریسورس پک‌ها؛ پک رمزدار با `Pack.zip.key` کنارش |
| `plugin_data/` | فایل‌های پلاگین‌ها |
| `ops.txt`، `white-list.txt`، `bans.json`، `banned-ips.json` | اپراتورها، لیست سفید، بن‌ها، آدرس‌های بن‌شده |

## server.properties

| کلید | معنی |
|---|---|
| `motd` | اسم سرور در لیست |
| `server-ip`، `server-port` | آدرس و پورت UDP |
| `max-players` | بیشترین تعداد بازیکن |
| `white-list` | فقط بازیکن‌های لیست سفید وارد شوند |
| `gamemode`، `force-gamemode` | حالت بازی اول؛ با `force-gamemode=on` در هر ورود |
| `difficulty` | سختی، از ۰ تا ۳ |
| `pvp` | بازیکن‌ها بتوانند هم را بزنند |
| `level-name`، `level-type` | اسم دنیای اول و نوعش اگر وجود نداشت: `normal`، `flat`، `void` یا `nether` |
| `level-seed`، `generator-settings` | seed و تنظیم زمین |
| `view-distance` | فاصله‌ی دید به چانک |
| `xbox-auth` | فقط اکانت‌های Xbox. **فقط** پشت پراکسی یا برای تست روی کامپیوتر خودتان خاموشش کنید، وگرنه هر کسی با هر اسمی وارد می‌شود. |

## server.yml

| کلید | معنی |
|---|---|
| `worlds` | دنیاهایی که اول کار باز شوند، مثل `[lobby, mine]` |
| `read-only-worlds` | دنیاهایی که تغییرشان ذخیره نشود (لابی، مینی‌گیم) |
| `proxies` | آدرس پراکسی‌ها؛ [شبکه](17-network.md) |
| `transports`، `nethernet` | روش‌های اتصال؛ [شبکه](17-network.md) |
| `encryption` | رمز کردن اتصال |
| `compression-level`، `compression-threshold` | فشرده‌سازی |
| `chunks-per-tick` | چند چانک در هر تیک به هر بازیکن برسد |
| `autosave-minutes` | هر چند دقیقه ذخیره شود؛ ۰ یعنی فقط موقع خاموش شدن |
| `save-player-data` | ذخیره‌ی بازیکن‌ها |
| `disabled-plugins` | اسم پلاگین‌هایی که روشن نشوند |
| `mysql`، `redis` | دیتابیس برای پلاگین‌ها؛ [دیتابیس](14-database.md) |
| `chunk-ticking` | رشد گیاه و بقیه‌ی کارهای خودبه‌خودی بلاک‌ها، برای هر دنیا جدا |
| `debug` | نوشتن جزئیات بیشتر در لاگ |

رشد گیاه پیش‌فرض خاموش است، چون مزرعه‌های بدون آبِ مپ‌های ساخته‌شده به خاک تبدیل می‌شوند.

</div>

```yaml
chunk-ticking:
  worlds: [survival]
```

<div dir="rtl">

## دستورها

| دستور | کارش |
|---|---|
| `/help`، `/list`، `/version`، `/plugins`، `/status` | اطلاعات |
| `/op`، `/deop`، `/kick`، `/ban`، `/pardon`، `/banlist`، `/ban-ip`، `/pardon-ip`، `/whitelist` | مدیریت بازیکن‌ها |
| `/me`، `/tell`، `/say`، `/title` | پیام |
| `/gamemode`، `/defaultgamemode`، `/spawnpoint`، `/give`، `/clear`، `/enchant`، `/effect`، `/xp`، `/kill` | بازیکن |
| `/tp`، `/world`، `/setworldspawn`، `/time`، `/difficulty`، `/seed`، `/particle` | دنیا |
| `/summon`، `/clearentities` | موجودات |
| `/transferserver`، `/save-all`، `/save-on`، `/save-off`، `/stop` | سرور |

در دستورها `@s` یعنی خودتان: `/give @s diamond 5`. پشت پراکسی `/ban-ip` فقط وقتی درست کار می‌کند که آدرس پراکسی در `proxies` نوشته شده باشد؛ وگرنه آدرس همه یکی است و همه بن می‌شوند.

دنیای تازه با `/world create زمین normal` ساخته می‌شود (اسم را انگلیسی بنویسید) و با `/world tp زمین` به آن می‌روید. `/world grow زمین on` رشد گیاه را تا خاموش شدن سرور روشن می‌کند.

`/clearentities npcs` و `texts` NPCها و متن‌های خود مپ را هم پاک می‌کنند.

</div>
