package server

import (
	"encoding/json"
	"math"
	"unicode/utf8"

	"github.com/CoreLightMc/BedrockProtocol/packet"
)

// Form is a window with buttons or fields: Menu, Dialog or CustomForm.
type Form interface {
	json() any
	// answer handles what the player chose; data is null if the player closed the form. It returns false for impossible answers.
	answer(p *Player, data []byte) bool
}

// Button is a button of a Menu.
type Button struct {
	Text string
	// Image is a picture in the resource packs ("textures/items/apple") or a web address. It may be empty.
	Image   string
	OnClick func(p *Player)
}

// Menu is a form with a list of buttons.
type Menu struct {
	Title, Content string
	Buttons        []Button
	OnClose        func(p *Player)
}

func (m *Menu) json() any {
	buttons := make([]map[string]any, len(m.Buttons))
	for i, b := range m.Buttons {
		buttons[i] = map[string]any{"text": b.Text}
		if b.Image != "" {
			kind := "path"
			if len(b.Image) > 7 && (b.Image[:7] == "http://" || b.Image[:7] == "https:/") {
				kind = "url"
			}
			buttons[i]["image"] = map[string]string{"type": kind, "data": b.Image}
		}
	}
	return map[string]any{"type": "form", "title": m.Title, "content": m.Content, "buttons": buttons}
}

func (m *Menu) answer(p *Player, data []byte) bool {
	var i *int
	if json.Unmarshal(data, &i) != nil || i != nil && (*i < 0 || *i >= len(m.Buttons)) {
		return false
	}
	if i == nil {
		if m.OnClose != nil {
			p.s.callback("form", m.OnClose, func() { m.OnClose(p) })
		}
	} else if f := m.Buttons[*i].OnClick; f != nil {
		p.s.callback("form", f, func() { f(p) })
	}
	return true
}

// Dialog is a question with two buttons. Closing it counts as No.
type Dialog struct {
	Title, Content, Yes, No string
	OnAnswer                func(p *Player, yes bool)
}

func (d *Dialog) json() any {
	return map[string]any{"type": "modal", "title": d.Title, "content": d.Content, "button1": d.Yes, "button2": d.No}
}

func (d *Dialog) answer(p *Player, data []byte) bool {
	var yes *bool
	if json.Unmarshal(data, &yes) != nil {
		return false
	}
	if d.OnAnswer != nil {
		p.s.callback("form", d.OnAnswer, func() { d.OnAnswer(p, yes != nil && *yes) })
	}
	return true
}

// CustomForm is a form with fields. OnSubmit gets a value for each field.
type CustomForm struct {
	Title    string
	Fields   []Field
	OnSubmit func(p *Player, a Answers)
	OnClose  func(p *Player)
}

// Answers are the values of a CustomForm's fields, by the position of the field.
type Answers []any

// Text is the value of an Input.
func (a Answers) Text(i int) string { s, _ := a[i].(string); return s }

// On is the value of a Toggle.
func (a Answers) On(i int) bool { b, _ := a[i].(bool); return b }

// Choice is the position of the chosen option of a Dropdown or StepSlider.
func (a Answers) Choice(i int) int { n, _ := a[i].(int); return n }

// Number is the value of a Slider.
func (a Answers) Number(i int) float64 { f, _ := a[i].(float64); return f }

// Field is a part of a CustomForm: Label, Input, Toggle, Slider, Dropdown or StepSlider.
type Field interface {
	json() any
	check(v any) (any, bool)
}

type (
	// Label is a text.
	Label struct{ Text string }
	// Input is a text field.
	Input struct{ Text, Hint, Default string }
	// Toggle is a switch.
	Toggle struct {
		Text    string
		Default bool
	}
	// Slider chooses a number.
	Slider struct {
		Text                    string
		Min, Max, Step, Default float64
	}
	// Dropdown chooses from a list.
	Dropdown struct {
		Text    string
		Options []string
		Default int
	}
	// StepSlider is a Dropdown that looks like a Slider.
	StepSlider Dropdown
)

func (f Label) json() any           { return map[string]any{"type": "label", "text": f.Text} }
func (Label) check(any) (any, bool) { return nil, true }
func (f Toggle) json() any {
	return map[string]any{"type": "toggle", "text": f.Text, "default": f.Default}
}
func (Toggle) check(v any) (any, bool) { b, ok := v.(bool); return b, ok }
func (f Input) json() any {
	return map[string]any{"type": "input", "text": f.Text, "placeholder": f.Hint, "default": f.Default}
}
func (Input) check(v any) (any, bool) {
	s, ok := v.(string)
	return s, ok && len(s) <= 1<<15 && utf8.ValidString(s)
}
func (f Slider) json() any {
	step := f.Step
	if step <= 0 {
		step = 1
	}
	return map[string]any{"type": "slider", "text": f.Text, "min": f.Min, "max": f.Max, "step": step, "default": max(f.Min, min(f.Max, f.Default))}
}
func (f Slider) check(v any) (any, bool) {
	n, ok := v.(float64)
	return n, ok && n >= f.Min-1e-4 && n <= f.Max+1e-4
}
func (f Dropdown) json() any {
	return map[string]any{"type": "dropdown", "text": f.Text, "options": f.Options, "default": f.Default}
}
func (f Dropdown) check(v any) (any, bool) {
	n, ok := v.(float64)
	return int(n), ok && n == math.Trunc(n) && n >= 0 && int(n) < len(f.Options)
}
func (f StepSlider) json() any {
	return map[string]any{"type": "step_slider", "text": f.Text, "steps": f.Options, "default": f.Default}
}
func (f StepSlider) check(v any) (any, bool) { return Dropdown(f).check(v) }

func (c *CustomForm) json() any {
	fields := make([]any, len(c.Fields))
	for i, f := range c.Fields {
		fields[i] = f.json()
	}
	return map[string]any{"type": "custom_form", "title": c.Title, "content": fields}
}

func (c *CustomForm) answer(p *Player, data []byte) bool {
	var values []any
	if json.Unmarshal(data, &values) != nil {
		return false
	}
	if values == nil {
		if c.OnClose != nil {
			p.s.callback("form", c.OnClose, func() { c.OnClose(p) })
		}
		return true
	}
	out := make(Answers, len(c.Fields))
	next := 0
	for i, f := range c.Fields {
		if _, label := f.(Label); label && len(values) != len(c.Fields) {
			continue // 1.21.70 and newer leave labels out
		}
		if next >= len(values) {
			return false
		}
		v, ok := f.check(values[next])
		if !ok {
			return false
		}
		out[i] = v
		next++
	}
	if next != len(values) {
		return false
	}
	if c.OnSubmit != nil {
		p.s.callback("form", c.OnSubmit, func() { c.OnSubmit(p, out) })
	}
	return true
}

// SendForm shows a form. The client can't show one while a window is open, so close that first with CloseWindow; the form then
// waits until it's gone.
func (p *Player) SendForm(f Form) {
	if p.closing.Load() {
		p.Do(func() {
			if v := p.view; v.closing {
				v.forms = append(v.forms, f)
			} else {
				p.sendForm(f)
			}
		})
		return
	}
	p.sendForm(f)
}

// mostForms is how many forms of a player can wait for an answer.
const mostForms = 100

func (p *Player) sendForm(f Form) {
	p.ui.Lock()
	p.formID++
	id := p.formID
	p.forms[id] = f
	delete(p.forms, id-mostForms) // or a client that never answers would fill the memory
	p.ui.Unlock()
	data := toJSON(f.json())
	p.onceThere(func() { p.Send(packet.ModalFormRequestPacket_Create(id, data)) })
}

func (p *Player) formResponse(pk *packet.ModalFormResponsePacket) {
	p.ui.Lock()
	f, ok := p.forms[pk.FormId]
	delete(p.forms, pk.FormId)
	p.ui.Unlock()
	if !ok {
		return
	}
	data := []byte("null")
	if pk.FormData != nil && len(*pk.FormData) < 1<<20 {
		data = []byte(*pk.FormData)
	}
	if !f.answer(p, data) {
		p.s.Log.Warn("impossible answer to a form", "player", p.Name())
	}
}
