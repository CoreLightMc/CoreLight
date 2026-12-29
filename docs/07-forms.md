# 7. Forms

[Guide index](GUIDE.md)

There are three types of forms. Responses arrive on the player's world loop. Values are validated, but game state may have changed since the form opened; recheck money and items **when the response arrives**.

## Button menu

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

`Image` is a resource-pack texture path or web URL and may be empty.

## Yes/no question

```go
p.SendForm(&server.Dialog{Title: "Clear", Content: "Delete all your items?", Yes: "Yes", No: "No", OnAnswer: func(p *server.Player, yes bool) {
	if yes {
		p.Inventory().Clear()
	}
}})
```

## Form with input fields

Read answers by field index. A `Label` also occupies an index.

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

`StepSlider` is like `Dropdown` but displayed as a slider. You can send the next form from the previous form's response handler.
