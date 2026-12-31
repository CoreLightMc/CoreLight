package server

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/CoreLightMc/BedrockProtocol/packet"
	"github.com/CoreLightMc/BedrockProtocol/types"
)

// CommandSender is who runs a command: a Player or the Console.
type CommandSender interface {
	Name() string
	SendMessage(string)
	HasPermission(string) bool
}

// Console is the window of the server.
type Console struct{ s *Server }

// Console is the sender of commands that are typed in the server's window.
func (s *Server) Console() *Console { return &Console{s} }

// Name is "CONSOLE".
func (*Console) Name() string { return "CONSOLE" }

// SendMessage writes to the log.
func (c *Console) SendMessage(m string) { c.s.Log.Info(Clean(m), "category", "COMMAND") }

// HasPermission is always true.
func (*Console) HasPermission(string) bool { return true }

// Command is something players can type with a slash.
type Command struct {
	Name        string
	Aliases     []string
	Description string
	Usage       string // such as "/kick <player> [reason]"
	// Permission is needed to use the command. If it's "", everyone can.
	Permission string
	// Params tells the client what to suggest. Without it there is one field for any text.
	Params [][]Param
	Run    func(sender CommandSender, args []string) error

	ctx *Context
}

// Param is one part of a command, for the suggestions in the client.
type Param struct {
	Name string
	// Options are the possible words. Without them, Type counts.
	Options  []string
	Type     ParamType
	Optional bool
}

// ParamType is what a Param without options takes.
type ParamType int64

const (
	Text     ParamType = ParamType(types.CommandParameterTypes_RAWTEXT) // everything until the end
	Word     ParamType = ParamType(types.CommandParameterTypes_ID)
	Integer  ParamType = ParamType(types.CommandParameterTypes_INT)
	Number   ParamType = ParamType(types.CommandParameterTypes_VAL)
	Target   ParamType = ParamType(types.CommandParameterTypes_SELECTION)
	Position ParamType = ParamType(types.CommandParameterTypes_POSITION)
)

// ErrUsage is returned by commands that were used wrongly. The sender sees how it's done.
var ErrUsage = errors.New("wrong usage")

// ErrNoPlayer is returned if a command names someone who isn't online.
var ErrNoPlayer = errors.New("that player isn't online")

type commandMap struct {
	mu     sync.RWMutex
	byName map[string]*Command
}

// AddCommand adds a command. If the name is taken, the new command replaces the old one, so plugins can
// change the server's own commands. Aliases that are taken are left out.
func (c *Context) AddCommand(cmd Command) {
	cmd.ctx = c
	c.Server.addCommand(cmd)
	for _, p := range c.Server.onlineNow() {
		p.Do(p.sendCommands)
	}
}

func (s *Server) addCommand(cmd Command) {
	m := &s.commands
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byName == nil {
		m.byName = map[string]*Command{}
	}
	cmd.Name = strings.ToLower(cmd.Name)
	m.byName[cmd.Name] = &cmd
	cmd.Aliases = slices.DeleteFunc(slices.Clone(cmd.Aliases), func(a string) bool {
		_, taken := m.byName[strings.ToLower(a)]
		return taken
	})
	for _, a := range cmd.Aliases {
		m.byName[strings.ToLower(a)] = &cmd
	}
}

func (m *commandMap) find(name string) *Command {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.byName[strings.ToLower(name)]
}

func (m *commandMap) removePlugin(ctx *Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for n, c := range m.byName {
		if c.ctx == ctx {
			delete(m.byName, n)
		}
	}
}

// Commands returns all commands, sorted by name.
func (s *Server) Commands() []*Command {
	s.commands.mu.RLock()
	defer s.commands.mu.RUnlock()
	var out []*Command
	for _, n := range sorted(s.commands.byName) {
		if c := s.commands.byName[n]; c.Name == n {
			out = append(out, c)
		}
	}
	return out
}

func (c *Command) allowed(by CommandSender) bool {
	return c.Permission == "" || by.HasPermission(c.Permission)
}

// Execute runs a command line (without the slash) as someone. It must be called in the loop where the sender is: the
// player's, or the server's for the console.
func (s *Server) Execute(by CommandSender, line string) {
	e := Call(s, &CommandEvent{Sender: by, Line: strings.TrimSpace(line)})
	if e.Cancelled() {
		return
	}
	args := SplitArgs(e.Line)
	if len(args) == 0 {
		return
	}
	if by.Name() != "CONSOLE" {
		s.Log.Info("Executed", "category", "COMMAND", "player", by.Name(), "line", s.commands.forLog(e.Line))
	}
	cmd := s.commands.find(args[0])
	if cmd == nil || !cmd.allowed(by) {
		by.SendMessage("§cUnknown command: " + Clean(args[0]) + ". Use /help for a list.")
		return
	}
	err := errors.New("the command crashed; the staff can find out more in the log")
	group := "commands"
	if cmd.ctx != nil {
		group = pluginGroup + cmd.ctx.Plugin.Name
	}
	s.timed(group, "command /"+cmd.Name, func() {
		s.protect("command /"+cmd.Name, func() { err = cmd.Run(by, args[1:]) })
	})
	cmd.answer(by, err)
}

func (cmd *Command) answer(by CommandSender, err error) {
	switch {
	case errors.Is(err, ErrUsage):
		usage := cmd.Usage
		if usage == "" {
			usage = "/" + cmd.Name
		}
		by.SendMessage("§cUsage: " + usage)
	case err != nil:
		by.SendMessage("§c" + strings.ToUpper(err.Error()[:1]) + err.Error()[1:] + ".")
	}
}

// With runs f, a part of a command that works on a player who may be in another world. If the player is where the sender is,
// f runs at once. Otherwise it runs in the player's loop, and the sender gets to see an error later.
func (s *Server) With(by CommandSender, p *Player, f func() error) error {
	if me, ok := by.(*Player); ok {
		if w := me.home.Load(); me == p || w != nil && p.in(w) {
			return f()
		}
	}
	if !p.Do(func() { new(Command).answer(by, f()) }) {
		return ErrNoPlayer
	}
	return nil
}

// secret commands of login plugins: what follows them is a password and must not be in the log.
var secretCommands = []string{"login", "l", "register", "reg", "changepassword", "changepass", "unregister"}

func (m *commandMap) forLog(line string) string {
	name, _, more := strings.Cut(line, " ")
	if more && slices.Contains(secretCommands, strings.ToLower(name)) {
		return name + " ***"
	}
	return Clean(line)
}

// SplitArgs splits a command line at spaces. Text in "quotes" stays together, and \" is a quote.
func SplitArgs(line string) []string {
	var out []string
	var b strings.Builder
	quoted, inWord := false, false
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\'):
			i++
			b.WriteRune(rs[i])
			inWord = true
		case r == '"':
			quoted = !quoted
			inWord = true
		case unicode.IsSpace(r) && !quoted:
			if inWord {
				out = append(out, b.String())
				b.Reset()
				inWord = false
			}
		default:
			b.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, b.String())
	}
	return out
}

// sendCommands tells the client which commands the player can use.
func (p *Player) sendCommands() {
	if p.stage == stagePacks {
		return
	}
	pk := packet.AvailableCommandsPacket_Create(nil, nil, nil, nil, nil, nil, nil, nil)
	values := map[string]int64{}
	enum := func(name string, words []string) int64 {
		var ix []int64
		for _, w := range words {
			i, ok := values[w]
			if !ok {
				i = int64(len(pk.EnumValues))
				values[w] = i
				pk.EnumValues = append(pk.EnumValues, w)
			}
			ix = append(ix, i)
		}
		pk.Enums = append(pk.Enums, types.NewCommandEnumRawData(name, ix))
		return int64(len(pk.Enums) - 1)
	}
	for _, c := range p.s.Commands() {
		if !c.allowed(p) || c.Name == "help" { // the client has its own /help
			continue
		}
		aliases := int64(-1)
		if len(c.Aliases) > 0 {
			aliases = enum(c.Name+"Aliases", append(slices.Clone(c.Aliases), c.Name)) // or the name itself doesn't show
		}
		forms := c.Params
		if forms == nil {
			forms = [][]Param{{{Name: "args", Type: Text, Optional: true}}}
		}
		var overloads []*types.CommandOverloadRawData
		for i, form := range forms {
			var params []*types.CommandParameterRawData
			for _, a := range form {
				t := packet.AvailableCommandsPacket_ConvertArg(p.Protocol(), int64(a.Type)) | packet.AvailableCommandsPacket_ARG_FLAG_VALID
				if len(a.Options) > 0 {
					t = packet.AvailableCommandsPacket_ARG_FLAG_ENUM | packet.AvailableCommandsPacket_ARG_FLAG_VALID |
						enum(fmt.Sprintf("%s_%s%d", c.Name, a.Name, i), a.Options)
				}
				params = append(params, types.NewCommandParameterRawData(a.Name, t, a.Optional, 0))
			}
			overloads = append(overloads, types.NewCommandOverloadRawData(false, params))
		}
		pk.CommandData = append(pk.CommandData, types.NewCommandRawData(c.Name, c.Description, 0, string(types.CommandPermissions_NORMAL), aliases, nil, overloads))
	}
	p.Send(pk)
}

// ---- permissions

// Default tells who has a permission without further ado.
type Default int

const (
	ForOps Default = iota
	ForEveryone
	ForNobody
)

// AddPermission says who has a permission from the start. Permissions that weren't added are for ops.
func (s *Server) AddPermission(name string, d Default) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.permissions[strings.ToLower(name)] = d
}

// HasPermission tells whether the player may do something. What was set for the player counts first, then the default.
func (p *Player) HasPermission(name string) bool {
	name = strings.ToLower(name)
	if v, ok := p.attachments[name]; ok {
		return v
	}
	// "shop.*" covers "shop.buy".
	for i := strings.LastIndexByte(name, '.'); i > 0; i = strings.LastIndexByte(name[:i], '.') {
		if v, ok := p.attachments[name[:i]+".*"]; ok {
			return v
		}
	}
	if v, ok := p.attachments["*"]; ok {
		return v
	}
	p.s.mu.RLock()
	d := p.s.permissions[name]
	p.s.mu.RUnlock()
	switch d {
	case ForEveryone:
		return true
	case ForNobody:
		return false
	}
	return p.IsOp()
}

// SetPermission gives the player a permission or takes it away, until they leave.
func (p *Player) SetPermission(name string, on bool) {
	p.attachments[strings.ToLower(name)] = on
	p.sendCommands()
}

// UnsetPermission undoes SetPermission.
func (p *Player) UnsetPermission(name string) {
	delete(p.attachments, strings.ToLower(name))
	p.sendCommands()
}

// IsOp tells whether the player is an operator, who may do nearly everything.
func (p *Player) IsOp() bool { return p.s.lists.isOp(p.Name()) }

// SetOp makes someone an operator, or not any more. They needn't be online.
func (s *Server) SetOp(name string, on bool) error {
	err := s.lists.change(func() { s.lists.ops = toggleName(s.lists.ops, name, on) })
	if p := s.Player(name); p != nil {
		p.Do(func() { p.sendAbilities(); p.sendCommands() })
	}
	return err
}
