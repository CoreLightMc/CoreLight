// Package homes shows how to use a MySQL database: players save places and go back to them.
//
// It needs a database in corelight.yml (mysql: host, user, password, database). Without one it stays off and says so.
package homes

import (
	"errors"
	"fmt"

	"corelight/server"
)

const table = `CREATE TABLE IF NOT EXISTS homes (
	player VARCHAR(16) NOT NULL,
	name VARCHAR(32) NOT NULL,
	world VARCHAR(64) NOT NULL,
	x DOUBLE NOT NULL, y DOUBLE NOT NULL, z DOUBLE NOT NULL,
	PRIMARY KEY (player, name)
)`

// home is a row of the table: the fields are matched with the columns by their names.
type home struct {
	Name, World string
	X, Y, Z     float64
}

func init() {
	server.Register(server.Plugin{Name: "Homes", Version: "1.0.0", Enable: enable})
}

func enable(ctx *server.Context) error {
	db, err := ctx.MySQL()
	if err != nil {
		return err
	}
	// The server is still starting, so waiting for the database is fine here. Later it never is.
	if _, err = db.Exec(table); err != nil {
		return err
	}
	h := &homes{ctx, db}
	h.command("sethome", "Saves this place as a home", h.set)
	h.command("home", "Goes to a home", h.visit)
	h.command("homes", "Lists your homes", h.list)
	return nil
}

type homes struct {
	ctx *server.Context
	db  *server.DB
}

func (h *homes) command(name, description string, run func(p *server.Player, home string)) {
	h.ctx.AddCommand(server.Command{Name: name, Description: description,
		Params: [][]server.Param{{{Name: "name", Type: server.Word, Optional: true}}},
		Run: func(by server.CommandSender, args []string) error {
			p, ok := by.(*server.Player)
			if !ok {
				return errors.New("only players can do this")
			}
			home := "home"
			if len(args) > 0 {
				home = args[0]
			}
			if len(home) > 32 {
				return errors.New("this name is too long")
			}
			run(p, home)
			return nil
		}})
}

func (h *homes) set(p *server.Player, name string) {
	// What the work needs is read here, in the loop of the player's world.
	l, player := p.Location(), p.Name()
	world := l.World.Name()
	server.AsyncFor(h.ctx, p, func() (struct{}, error) {
		// This runs beside the game and may wait. It must not touch players, worlds or entities.
		_, err := h.db.Exec("REPLACE INTO homes (player, name, world, x, y, z) VALUES (?, ?, ?, ?, ?, ?)", player, name, world, l.Pos.X, l.Pos.Y, l.Pos.Z)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		// This runs in the loop of the world where the player is now. If the player has left, it isn't called.
		if h.failed(p, err) {
			return
		}
		p.Messagef("§aYour home %q is here now", name)
	})
}

type found struct {
	home
	ok bool
}

func (h *homes) visit(p *server.Player, name string) {
	player := p.Name()
	server.AsyncFor(h.ctx, p, func() (found, error) {
		v, ok, err := server.Row[home](h.db, "SELECT name, world, x, y, z FROM homes WHERE player = ? AND name = ?", player, name)
		return found{v, ok}, err
	}, func(v found, err error) {
		if h.failed(p, err) {
			return
		}
		w := h.ctx.Server.World(v.World)
		if !v.ok || w == nil {
			p.Messagef("§cYou have no home %q", name)
			return
		}
		p.Teleport(server.Location{World: w, Pos: server.Vec3{X: v.X, Y: v.Y, Z: v.Z}})
	})
}

func (h *homes) list(p *server.Player, _ string) {
	player := p.Name()
	server.AsyncFor(h.ctx, p, func() ([]home, error) {
		return server.Rows[home](h.db, "SELECT name, world, x, y, z FROM homes WHERE player = ? ORDER BY name", player)
	}, func(list []home, err error) {
		if h.failed(p, err) {
			return
		}
		p.Messagef("§7You have %d homes", len(list))
		for _, v := range list {
			p.SendMessage(fmt.Sprintf("§f%s §7in %s at %.0f %.0f %.0f", v.Name, v.World, v.X, v.Y, v.Z))
		}
	})
}

func (h *homes) failed(p *server.Player, err error) bool {
	if err == nil {
		return false
	}
	h.ctx.Log.Error("the database didn't answer", "err", err)
	p.SendMessage("§cThat didn't work, please try again later")
	return true
}
