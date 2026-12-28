<div dir="rtl">

# ۷. فرم

[فهرست راهنما](../GUIDE.md)

سه نوع فرم هست. جواب‌ها در حلقه‌ی دنیای بازیکن می‌آیند. مقدارها بررسی شده‌اند، ولی وضعیت بازی شاید از زمان باز شدن فرم عوض شده باشد؛ پول و آیتم را **موقع جواب** دوباره نگاه کنید.

## منوی دکمه‌ای

</div>

```go
p.SendForm(&server.Menu{
	Title:   "§lWarps",
	Content: "Where do you want to go?",
	Buttons: []server.Button{
		{Text: "Spawn", Image: "textures/items/compass_item", OnClick: func(p *server.Player) {
			p.Teleport(p.Server().DefaultWorld().SpawnLocation())
		}},
		{Text: "Close"},
	},
	OnClose: func(p *server.Player) { p.SendTip("Bye") },
})
```

<div dir="rtl">

`Image` مسیر عکس در ریسورس پک یا یک آدرس وب است و می‌تواند خالی باشد.

## سؤال بله یا نه

</div>

```go
p.SendForm(&server.Dialog{Title: "Clear", Content: "Delete all your items?", Yes: "Yes", No: "No", OnAnswer: func(p *server.Player, yes bool) {
	if yes {
		p.Inventory().Clear()
	}
}})
```

<div dir="rtl">

## فرم با ورودی

جواب‌ها با شماره‌ی فیلد خوانده می‌شوند. `Label` هم یک شماره می‌گیرد.

</div>

```go
p.SendForm(&server.CustomForm{
	Title: "Settings",
	Fields: []server.Field{
		server.Label{Text: "Choose what you like"},                         // 0
		server.Input{Text: "Nickname", Hint: "Steve"},                      // 1
		server.Toggle{Text: "Show the scoreboard", Default: true},          // 2
		server.Slider{Text: "Volume", Min: 0, Max: 100, Step: 5},           // 3
		server.Dropdown{Text: "Colour", Options: []string{"Red", "Green"}}, // 4
	},
	OnSubmit: func(p *server.Player, a server.Answers) {
		nick, show, volume, colour := a.Text(1), a.On(2), a.Number(3), a.Choice(4)
		p.Messagef("%s %t %.0f %d", nick, show, volume, colour)
	},
})
```

<div dir="rtl">

`StepSlider` مثل `Dropdown` است ولی شکل اسلایدر دارد. فرم بعدی را می‌شود داخل جواب فرم قبلی فرستاد.

</div>
