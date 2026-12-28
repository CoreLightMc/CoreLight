<div dir="rtl">

# ۱۰. آیتم، اینونتوری و دستور ساخت

[فهرست راهنما](../GUIDE.md)

`item.Stack` یک **مقدار** است: `With…`ها یک کپی تازه می‌دهند و آیتم اصلی عوض نمی‌شود. برای تغییر آیتم داخل اینونتوری باید دوباره با `SetItem` گذاشتش.

## ساختن

</div>

```go
sword := item.Must("diamond_sword", 1). // اسم اشتباه: panic؛ فقط برای اسم‌های ثابت
	WithCustomName("§r§bIce sword").
	WithLore("§r§7Very cold").
	WithEnchantment(9, 5) // 9 = sharpness

typed, err := item.Parse("golden_apple", 3) // برای متنی که کاربر یا فایل نوشته
if err != nil {
	return err
}
p.Give(sword, typed)
```

<div dir="rtl">

اسم بدون پیشوند یعنی `minecraft:`. آیتم سفارشی با اسم کاملش: `item.Must("example:ruby", 1)`. شماره‌ی انچنت از اسمش: `id, max, ok := item.ParseEnchantment("sharpness")`.

خواندن: `s.Name`، `s.Count`، `s.Empty()`، `s.CustomName()`، `s.Lore()`، `s.Enchantment(9)`، `s.Damage()` (خرابی)، `s.SameType(other)`.

## داده‌ی مخفی روی آیتم

برای شناختن آیتم‌های خودتان به اسمش تکیه نکنید؛ بازیکن در سندان اسم می‌گذارد.

</div>

```go
key := item.Must("tripwire_hook", 1).WithTag("crate", nbt.String("rare"))
p.Give(key)
if p.HeldItem().NBT.GetString("crate") == "rare" {
	p.SetHeldItem(p.HeldItem().WithCount(p.HeldItem().Count - 1))
}
```

<div dir="rtl">

## اینونتوری

`p.Inventory()` (۰ تا ۸ نوار پایین)، `p.Armor()` (۰ کلاه تا ۳ کفش)، `p.OffHand()`، `p.EnderChest()`، `w.Container(at)` (صندوق؛ `nil` اگر نباشد).

</div>

```go
inv := p.Inventory()
price := item.Must("emerald", 10)
if !inv.Contains(price) {
	return errors.New("you need 10 emeralds")
}
inv.Remove(price)
left := inv.Add(item.Must("diamond", 64)) // هرچه جا نشد
for _, s := range left {
	w.DropItem(p.Location().Pos, s, nil)
}
inv.SetItem(8, item.Must("compass", 1))
```

<div dir="rtl">

بقیه: `Item(slot)`، `Items()`، `Count(stack)`، `Room(stack)`، `First(stack)`، `FirstEmpty()`، `Swap(a, b)`، `Clear()`، `OnChange(f)`.

جلوی جابه‌جا کردن آیتم را با `server.InventoryTransactionEvent` بگیرید، و جلوی انداختن را با `server.PlayerDropItemEvent`.

## ذخیره‌ی آیتم

</div>

```go
saved := p.HeldItem().Save(0) // *nbt.Compound، با همه‌ی جزئیات
back, _, err := item.Load(saved)
if err != nil {
	return err
}
p.Give(back)
```

<div dir="rtl">

## دستور ساخت

</div>

```go
gem, stick := item.Any("diamond"), item.Any("stick")
err := s.AddRecipe(
	// شکل‌دار: ۱ ستون، از بالا به پایین
	&item.Recipe{Station: item.CraftingTable, Width: 1, Input: []item.Ingredient{gem, gem, stick}, Output: []item.Stack{item.Must("diamond_sword", 1)}},
	// بدون شکل: Width صفر
	&item.Recipe{Station: item.CraftingTable, Input: []item.Ingredient{item.Tagged("minecraft:planks"), stick}, Output: []item.Stack{item.Must("chest", 1)}},
	// کوره
	&item.Recipe{Station: "furnace", Input: []item.Ingredient{item.Any("rotten_flesh")}, Output: []item.Stack{item.Must("leather", 1)}},
)
if err != nil {
	return err
}
s.RemoveRecipes(func(r *item.Recipe) bool {
	return len(r.Output) > 0 && r.Output[0].Name == "minecraft:tnt"
})
```

<div dir="rtl">

خانه‌ی خالی در دستور شکل‌دار `item.Ingredient{}` است.

دستورهای خاص خود بازی (تعمیر دو ابزار، کپی کتاب و بنر، ستاره‌ی آتش‌بازی و موشک، گلدان تزیینی) با `s.RemoveSpecialRecipes()` برداشته می‌شوند.

## کتاب و نقشه

</div>

```go
p.Give(server.NewBook("Rules", "Staff", "Be nice.", "Page two"))
for i, page := range server.BookPages(p.HeldItem()) {
	p.Messagef("%d: %s", i+1, page)
}
m := w.NewMap(pos, 0) // بزرگی از ۰ تا ۴؛ همراه دنیا ذخیره می‌شود
m.Draw(func(x, y int) color.RGBA { return color.RGBA{R: uint8(x * 2), G: uint8(y * 2), A: 255} }) // ۱۲۸ در ۱۲۸ نقطه، مثلاً یک عکس
p.Give(m.Item())
```
