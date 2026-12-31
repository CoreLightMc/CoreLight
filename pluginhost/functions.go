package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/png" // for skins
	"log/slog"
	"runtime"
	"strings"
	"weak"

	"corelight/block"
	"corelight/item"
	"corelight/server"
	"corelight/world"

	"github.com/google/uuid"
)

// early are the functions that can be used while a plugin is loaded, when there's no server yet.
var early = map[string]bool{
	"server_name": true, "server_version": true, "server_api_version": true, "server_log": true,
	"server_register_item": true, "server_register_block": true, "server_add_resource_pack": true,
	"server_read_file": true, "server_write_file": true, "server_delete_file": true, "server_list_files": true,
	"server_item": true, "server_item_of": true, "server_item_info": true, "server_enchantment": true, "server_effect": true, "server_block": true,
	"block_state": true, "block_name": true, "block_is": true, "block_property": true, "block_with": true, "block_with_look": true, "block_hardness": true,
	"block_breakable": true, "block_solid": true, "block_air": true, "block_liquid": true, "block_light": true, "block_drops": true,
}

func init() {
	functions["server_listen"] = func(c *call) {
		event, priority, all, cb := c.r.str(), c.readPriority(), c.r.bool(), c.readCallback(false)
		if c.failed() {
			return
		}
		f := listeners[event]
		if f == nil {
			c.failf("this version of the server doesn't know the event %q; it must be updated", event)
			return
		}
		f(c.l, server.Priority(priority), all, cb)
	}
	// It's a question that must have an answer, also long after the player has left.
	functions["player_online"] = func(c *call) {
		p, ok := c.l.p.host.players.get(int64(c.r.int()))
		c.w.bool(ok && p.Online())
	}
}

func (c *call) apiVersion() string { return APIVersion }

func (c *call) log(level int, text string) {
	c.l.p.log.Log(context.Background(), []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}[level], line(text))
}

func (c *call) pluginNames() (out []string) {
	for _, p := range c.server().Plugins() {
		out = append(out, p.Name)
	}
	return out
}

// ---- worlds

func (c *call) unloadWorld(w *server.World, done func(server.Spot, string) error) error {
	l, s := c.l, c.server()
	return s.UnloadWorld(w, func(err error) {
		text := ""
		if err != nil {
			text = err.Error()
		}
		l.guard(server.SpotOf(s), "world unloaded", func(at server.Spot) { done(at, text) })
	})
}

// guard runs a function that the plugin has left somewhere, so that it counts as the plugin's.
func (l *life) guard(at server.Spot, what string, f func(at server.Spot)) {
	if l.ctx.Enabled() {
		l.ctx.Guard(at, what, func() { f(at) })
	}
}

func (c *call) setBlock(w *server.World, p world.BlockPos, b block.ID) {
	if !w.Loaded(p) {
		c.failf("the world isn't loaded at %d %d %d", p.X, p.Y, p.Z)
		return
	}
	w.SetBlock(p, b)
}

func (c *call) setBlocks(w *server.World, list []wireBlockChange) {
	for _, b := range list {
		if c.setBlock(w, b.Pos, b.Block); c.failed() {
			return
		}
	}
}

func (c *call) ray(w *server.World, from, to server.Vec3) (wireBlockHit, bool) {
	h, ok := w.RayBlock(from, to)
	return wireBlockHit{h.Pos, h.ID, h.Face, h.At}, ok
}

// ---- commands and tasks

func (c *call) addCommand(v wireCommand, run func(server.Spot, wireSender, []string) error) {
	if v.Name == "" || strings.ContainsAny(v.Name, " /\n") {
		c.failf("%q can't be the name of a command", v.Name)
		return
	}
	l, s := c.l, c.server()
	cmd := server.Command{Name: v.Name, Aliases: v.Aliases, Description: v.Description, Usage: v.Usage, Permission: v.Permission}
	kinds := []server.ParamType{server.Text, server.Word, server.Integer, server.Number, server.Target, server.Position}
	for _, list := range v.Params {
		var out []server.Param
		for _, p := range list.Params {
			out = append(out, server.Param{Name: p.Name, Options: p.Options, Type: kinds[p.Kind], Optional: p.Optional})
		}
		cmd.Params = append(cmd.Params, out)
	}
	cmd.Run = func(by server.CommandSender, args []string) error {
		p, ok := by.(*server.Player)
		at := server.SpotOf(s)
		if ok {
			at = server.SpotOf(p)
		}
		err := run(at, wireSender{p}, args)
		if errors.Is(err, errAnswer) || errors.Is(err, errOver) || isCrash(err) {
			return errors.New("the command has failed; the staff can find out more in the log")
		}
		return err
	}
	l.ctx.AddCommand(cmd)
}

func (c *call) run(at server.Place, f func(server.Spot) error) bool {
	return c.l.ctx.Run(at, "work", func() { f(server.SpotOf(at)) })
}

func (c *call) later(at server.Place, ticks int, f func(server.Spot) error) *task {
	return c.task(func(done func()) *server.Task {
		return c.l.ctx.LaterFor(at, int64(ticks), func() { done(); f(server.SpotOf(at)) })
	})
}

func (c *call) every(at server.Place, ticks int, f func(server.Spot) error) *task {
	return c.task(func(func()) *server.Task {
		return c.l.ctx.EveryFor(at, int64(ticks), func() { f(server.SpotOf(at)) })
	})
}

func (c *call) task(plan func(done func()) *server.Task) *task {
	l := c.l
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.tasks) >= mostTasks {
		c.failf("the plugin has planned %d tasks, which is too much", mostTasks)
		return &task{}
	}
	if l.tasks == nil {
		l.tasks = map[int64]weak.Pointer[server.Task]{}
	}
	l.lastTask++
	id := l.lastTask
	forget := func() {
		l.mu.Lock()
		delete(l.tasks, id)
		l.mu.Unlock()
	}
	t := plan(forget)
	l.tasks[id] = weak.Make(t)
	runtime.AddCleanup(t, func(struct{}) { forget() }, struct{}{}) // cancelled, or the player has left
	return &task{id, t}
}

func (c *call) cancelTask(t *task) {
	if t.task != nil {
		t.task.Cancel()
	}
	c.l.mu.Lock()
	delete(c.l.tasks, t.id)
	c.l.mu.Unlock()
}

// ---- other plugins

func (c *call) provide(name string, f func(server.Spot, string, []byte) ([]byte, error)) {
	h := c.l.p.host
	h.mu.Lock()
	defer h.mu.Unlock()
	if c.l.provided == nil {
		c.l.provided = map[string]provided{}
	}
	c.l.provided[name] = f
}

func (c *call) call(plugin, name string, data []byte) ([]byte, error) {
	h := c.l.p.host
	h.mu.Lock()
	var f provided
	p := h.plugins[strings.ToLower(plugin)]
	on := p != nil && p.life != nil && !p.life.over.Load()
	if on {
		f = p.life.provided[name]
	}
	h.mu.Unlock()
	switch {
	case !on:
		return nil, fmt.Errorf("the plugin %s isn't there", plugin)
	case f == nil:
		return nil, fmt.Errorf("the plugin %s has no function %q", plugin, name)
	}
	out, err := f(c.at, c.l.p.Name, data)
	if err != nil {
		return nil, fmt.Errorf("the function %q of %s has failed: %w", name, plugin, err)
	}
	return out, nil
}

// ---- what is added to the game

func (c *call) registerItem(v wireCustomItem) error {
	return c.once("item "+v.Name, func() error { return item.Add(c.customItem(v)) })
}

func (c *call) registerBlock(v wireCustomBlock) error {
	return c.once("block "+v.Name, func() error { _, err := block.Add(c.customBlock(v)); return err })
}

func (c *call) addPack(zip []byte) error {
	return c.once(fmt.Sprintf("resource pack %d", c.l.packs), func() error { c.l.packs++; return server.AddResourcePack(zip) })
}

// once adds something to the game. A plugin that is started again after a crash adds the same things again, which are still there.
func (c *call) once(what string, add func() error) error {
	p := c.l.p
	if p.added[what] {
		if p.closed {
			return nil
		}
		return errors.New("it was added already")
	}
	if p.closed {
		return errors.New("this can only be added when the server starts, not when the plugin is started again")
	}
	if err := add(); err != nil {
		return err
	}
	p.added[what] = true
	return nil
}

func (c *call) addRecipe(v wireRecipe) error {
	r := recipe(v)
	if err := c.server().AddRecipe(r); err != nil {
		return err
	}
	c.l.recipes = append(c.l.recipes, r)
	return nil
}

func (c *call) removeRecipes(output string) {
	want, ok := item.New(output, 1)
	if !ok {
		c.failf("there is no item %q", output)
		return
	}
	c.server().RemoveRecipes(func(r *item.Recipe) bool { return len(r.Output) == 1 && r.Output[0].Name == want.Name })
}

// ---- forms and menus

func (c *call) sendMenu(p *server.Player, title, text string, buttons []wireFormButton, answer func(server.Spot, *server.Player, int) error) {
	l := c.l
	reply := func(n int) func(p *server.Player) {
		return func(p *server.Player) {
			l.guard(server.SpotOf(p), "form", func(at server.Spot) { answer(at, p, n) })
		}
	}
	m := &server.Menu{Title: title, Content: text, OnClose: reply(-1)}
	for i, b := range buttons {
		m.Buttons = append(m.Buttons, server.Button{Text: b.Text, Image: b.Image, OnClick: reply(i)})
	}
	p.SendForm(m)
}

func (c *call) sendDialog(p *server.Player, title, text, yes, no string, answer func(server.Spot, *server.Player, bool) error) {
	l := c.l
	p.SendForm(&server.Dialog{Title: title, Content: text, Yes: yes, No: no, OnAnswer: func(p *server.Player, yes bool) {
		l.guard(server.SpotOf(p), "form", func(at server.Spot) { answer(at, p, yes) })
	}})
}

func (c *call) sendForm(p *server.Player, title string, fields []wireFormField, answer func(server.Spot, *server.Player, *wireFormAnswers) error) {
	l := c.l
	reply := func(p *server.Player, a *wireFormAnswers) {
		l.guard(server.SpotOf(p), "form", func(at server.Spot) { answer(at, p, a) })
	}
	f := &server.CustomForm{Title: title, OnClose: func(p *server.Player) { reply(p, nil) }, OnSubmit: func(p *server.Player, a server.Answers) {
		out := &wireFormAnswers{Fields: make([]wireFormAnswer, len(fields))}
		for i := range fields {
			out.Fields[i] = wireFormAnswer{Text: a.Text(i), On: a.On(i), Option: a.Choice(i), Number: a.Number(i)}
		}
		reply(p, out)
	}}
	for _, v := range fields {
		made, err := field(v)
		if err != nil {
			c.fail(err)
			return
		}
		f.Fields = append(f.Fields, made)
	}
	p.SendForm(f)
}

func (c *call) newMenu(title string, size int, click func(server.Spot, wireMenuClick) (bool, error), closed func(server.Spot, *server.Player) error) (*menu, error) {
	if size != 5 && size != 9 && size != 27 && size != 54 {
		return nil, fmt.Errorf("a chest menu can have 5, 9, 27 or 54 slots, not %d", size)
	}
	l := c.l
	if len(l.menus) >= mostMenus {
		return nil, fmt.Errorf("the plugin has %d menus; delete those that aren't needed any more", mostMenus)
	}
	l.last++
	m := &menu{server.NewChestMenu(title, size), l.last}
	m.OnClick = func(k *server.Click) {
		l.guard(server.SpotOf(k.Player), "menu", func(at server.Spot) {
			if ok, err := click(at, wireMenuClick{k.Player, m, k.Slot, k.Item, k.New}); ok && err == nil {
				k.Allow()
			}
		})
	}
	m.OnClose = func(p *server.Player) {
		l.guard(server.SpotOf(p), "menu", func(at server.Spot) { closed(at, p) })
	}
	if l.menus == nil {
		l.menus = map[int64]*menu{}
	}
	l.menus[m.id] = m
	return m, nil
}

func (c *call) deleteMenu(m *menu) { delete(c.l.menus, m.id) }

// ---- players

// here checks another player that a function needs.
func (c *call) here(p *server.Player) bool {
	if p != nil && !c.at.Holds(p) {
		c.failf("%s is somewhere else", p.Name())
		return false
	}
	return true
}

func (c *call) damageBy(p, attacker *server.Player, amount float64, cause server.Cause) bool {
	return c.here(attacker) && p.DamageBy(attacker, amount, cause)
}

func (c *call) teleportThen(p *server.Player, to server.Location, f func(server.Spot) error) bool {
	l := c.l
	return p.TeleportThen(to, func() {
		l.guard(server.SpotOf(p), "arrival", func(at server.Spot) { f(at) })
	})
}

// ---- entities

func (c *call) dropItem(w *server.World, at server.Vec3, s item.Stack) server.Entity {
	if d := w.DropItem(at, s, nil); d != nil {
		return d
	}
	return nil
}

func (c *call) spawnMob(w *server.World, kind string, at server.Location) server.Entity {
	if m := w.SpawnMob(kind, at); m != nil {
		return m
	}
	return nil
}

func (c *call) spawnText(w *server.World, at server.Vec3, text string) server.Entity {
	t := w.SpawnText(at, text)
	if t == nil {
		c.failf("the text couldn't be put there")
		return nil
	}
	remember(c.l, w, t, (*server.FloatingText).Remove)
	return t
}

func (c *call) spawnNPC(w *server.World, at server.Location, name string, click func(server.Spot, *server.Player) error) server.Entity {
	n := w.SpawnNPC(at, name, plainSkin())
	if n == nil {
		c.failf("the NPC couldn't be put there")
		return nil
	}
	l := c.l
	n.OnClick = func(p *server.Player) {
		l.guard(server.SpotOf(p), "npc", func(at server.Spot) { click(at, p) })
	}
	remember(l, w, n, (*server.NPC).Remove)
	return n
}

// left is an entity that belongs to the plugin and isn't saved. After a crash it's removed, or else there would be two of each when
// the plugin starts again.
type left struct {
	there  func() bool
	remove func()
}

func remember[T any](l *life, w *server.World, e *T, remove func(*T)) {
	if len(l.leaves) >= l.lookAt {
		kept := l.leaves[:0]
		for _, x := range l.leaves {
			if x.there() {
				kept = append(kept, x)
			}
		}
		clear(l.leaves[len(kept):])
		l.leaves = kept
		l.lookAt = max(64, 2*len(kept))
	}
	p := weak.Make(e)
	l.leaves = append(l.leaves, left{func() bool { return p.Value() != nil }, func() {
		w.Do(func() {
			if e := p.Value(); e != nil {
				remove(e)
			}
		})
	}})
}

func (c *call) launch(w *server.World, kind string, by *server.Player, at, motion server.Vec3) server.Entity {
	if !c.here(by) {
		return nil
	}
	if a := w.Launch(kind, by, at, motion, item.Stack{}); a != nil {
		return a
	}
	return nil
}

// Most entities can do these three.
type looks interface {
	ShowNameAlways(bool)
	SetScale(float64)
	SetInvisible(bool)
}

func with[T any](e server.Entity, f func(T)) {
	if v, ok := e.(T); ok {
		f(v)
	}
}

func (c *call) showNameAlways(e server.Entity, on bool) {
	with(e, func(e looks) { e.ShowNameAlways(on) })
}
func (c *call) setInvisible(e server.Entity, on bool) {
	with(e, func(e looks) { e.SetInvisible(on) })
}
func (c *call) setScale(e server.Entity, v float64) { with(e, func(e looks) { e.SetScale(v) }) }

func (c *call) entityItem(e server.Entity) (s item.Stack, ok bool) {
	with(e, func(e interface{ Item() item.Stack }) { s = e.Item() })
	return s, !s.Empty()
}

func (c *call) setPickupDelay(e server.Entity, ticks int) {
	with(e, func(e *server.DroppedItem) { e.SetPickupDelay(ticks) })
}

func (c *call) entityHealth(e server.Entity) (v float64) {
	with(e, func(m *server.Mob) { v = m.Health() })
	return v
}
func (c *call) entityMaxHealth(e server.Entity) (v float64) {
	with(e, func(m *server.Mob) { v = m.MaxHealth() })
	return v
}
func (c *call) setEntityHealth(e server.Entity, v float64) {
	with(e, func(m *server.Mob) { m.SetHealth(v) })
}
func (c *call) setEntityMaxHealth(e server.Entity, v float64) {
	with(e, func(m *server.Mob) { m.SetMaxHealth(v) })
}
func (c *call) damageEntity(e server.Entity, amount float64, cause server.Cause) (ok bool) {
	with(e, func(m *server.Mob) { ok = m.Damage(amount, cause) })
	return ok
}
func (c *call) setInvulnerable(e server.Entity, on bool) {
	with(e, func(m *server.Mob) { m.Invulnerable = on })
}
func (c *call) setBaby(e server.Entity, on bool) { with(e, func(m *server.Mob) { m.SetBaby(on) }) }
func (c *call) setOnFire(e server.Entity, seconds int) {
	with(e, func(m *server.Mob) { m.SetOnFire(seconds) })
}
func (c *call) lookAt(e server.Entity, at server.Vec3) {
	with(e, func(e interface{ LookAt(server.Vec3) }) { e.LookAt(at) })
}
func (c *call) entityOwner(e server.Entity) (p *server.Player) {
	with(e, func(e *server.Projectile) { p = e.Owner() })
	return p
}
func (c *call) setText(e server.Entity, text string) {
	with(e, func(e *server.FloatingText) { e.SetText(text) })
}
func (c *call) setSkinOf(e server.Entity, p *server.Player) {
	with(e, func(n *server.NPC) { n.SetSkin(p.Skin()) })
}
func (c *call) setWatchRange(e server.Entity, blocks float64) {
	with(e, func(n *server.NPC) { n.Watches = blocks })
}
func (c *call) swing(e server.Entity) { with(e, func(n *server.NPC) { n.Swing() }) }

func (c *call) setEquipment(e server.Entity, held, offHand item.Stack, armor []item.Stack) {
	if len(armor) > 4 {
		c.failf("there are 4 pieces of armour, not %d", len(armor))
		return
	}
	var a [4]item.Stack
	copy(a[:], armor)
	with(e, func(n *server.NPC) {
		n.SetHeldItem(held)
		n.SetOffHand(offHand)
		n.SetArmor(a[0], a[1], a[2], a[3])
	})
}

func (c *call) setSkin(e server.Entity, png []byte) error {
	size, _, err := image.DecodeConfig(bytes.NewReader(png))
	if err != nil {
		return err
	}
	if size.Width > 1024 || size.Height > 1024 { // before memory is taken for it
		return errors.New("a skin can't have more than 1024 pixels on a side")
	}
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return err
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	s, err := server.NewSkin(uuid.NewString(), b.Dx(), b.Dy(), out.Pix, "", "")
	if err != nil {
		return err
	}
	with(e, func(n *server.NPC) { n.SetSkin(s) })
	return nil
}

// plainSkin is what NPCs look like until they get a skin of their own.
func plainSkin() *server.Skin {
	const size = 64
	pixels := make([]byte, 0, size*size*4)
	for y := range size {
		for x := range size {
			switch {
			case y >= 8 && y < 16 && x < 32 || y < 8 && x >= 8 && x < 24: // the head
				pixels = append(pixels, 222, 178, 140, 255)
			case y >= 16 && y < 32 && x >= 16 && x < 56: // body and arm
				pixels = append(pixels, 70, 110, 160, 255)
			case y >= 16 && y < 32 && x < 16 || y >= 48 && x >= 16 && x < 32: // legs
				pixels = append(pixels, 60, 60, 80, 255)
			case y >= 48 && x >= 32 && x < 48: // the other arm
				pixels = append(pixels, 70, 110, 160, 255)
			default:
				pixels = append(pixels, 0, 0, 0, 0)
			}
		}
	}
	s, _ := server.NewSkin(uuid.NewString(), size, size, pixels, "", "")
	return s
}
