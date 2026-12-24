// Package staleset is a fixture of the stale-set rule.
package staleset

import (
	"strings"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
)

type Item struct {
	ID   int
	Name string
}

type Contact struct{ Name, Email string }

func (f *Contact) Trim() { f.Name = strings.TrimSpace(f.Name) }

func Twice() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(count + 1)
		setCount.Set(count + 1) // want stale-set `comes after the setCount.Set of line 24, but count is still the value of this build, so it overwrites that update; compute from the current state: setCount.Update(func(count int) int { return count + 1 })`
	}), Textf("%d", count))
}

func OneLine() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() { setCount.Set(count + 1); setCount.Set(count + 1) }), Textf("%d", count)) // want stale-set `comes after`
}

func AfterUpdate() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Update(func(n int) int { return n * 2 })
		setCount.Set(1 + count) // want stale-set `after the setCount.Update of line 37`
	}), Textf("%d", count))
}

func Three() tela.Node {
	items, setItems := tela.UseState([]Item(nil))
	return Button(OnClick(func() {
		setItems.Set(append(items, Item{ID: 1}))
		setItems.Set(append(items, Item{ID: 2})) // want stale-set `line 45`
		setItems.Set(append(items, Item{ID: 3})) // want stale-set `line 46`
	}), Textf("%d", len(items)))
}

// The first one may run, or may not.
func MaybeBefore(on bool) tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		if on {
			setCount.Set(0)
		}
		setCount.Set(count + 1) // want stale-set `line 56`
	}), Textf("%d", count))
}

func Declared() tela.Node {
	var count, setCount = tela.UseState(0.5)
	return Button(OnClick(func() {
		setCount.Set(1)
		setCount.Set(count / 2) // want stale-set `func(count float64) float64 { return count / 2 }`
	}), Textf("%v", count))
}

func Loop(names []string) tela.Node {
	items, setItems := tela.UseState([]Item(nil))
	return Button(OnClick(func() {
		for i, name := range names {
			setItems.Set(append(items, Item{ID: i, Name: name})) // want stale-set `runs in a loop, and items is the value of the same build in every pass`
		}
	}), Textf("%d", len(items)))
}

func Ticker(c <-chan time.Time) tela.Node {
	count, setCount := tela.UseState(0)
	tela.UseEffect(func() func() {
		go func() {
			for {
				select {
				case <-c:
					setCount.Set(count + 1) // want stale-set `runs in a loop`
				}
			}
		}()
		return nil
	}, tela.Once)
	return Textf("%d", count)
}

func Labels(rows [][]int) tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
	rows:
		for _, row := range rows {
			for _, n := range row {
				if n > 0 {
					setCount.Set(count + n) // want stale-set `runs in a loop`
					continue rows
				}
				if len(row) > 2 {
					setCount.Set(count - n) // missed: in another pass, n was not <= 0
					break rows
				}
			}
		}
	}), Textf("%d", count))
}

func Fallthrough(k int) tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		switch k {
		case 1:
			setCount.Set(0)
			fallthrough
		case 2:
			setCount.Set(count + 2) // want stale-set `comes after`
		}
	}), Textf("%d", count))
}

// The state is a field of the variable, or the variable a part of another.
func Fields() tela.Node {
	form, setForm := tela.UseState(Contact{})
	return Button(OnClick(func() {
		setForm.Set(Contact{Name: "a", Email: form.Email})
		setForm.Set(Contact{Name: form.Name, Email: "b"}) // want stale-set `func(form Contact) Contact`
	}), Text(form.Name))
}

func Generic[T any](first T) tela.Node {
	list, setList := tela.UseState([]T{})
	return Button(OnClick(func() {
		setList.Set(append(list, first))
		setList.Set(append(list, first)) // want stale-set `func(list []T) []T`
	}), Textf("%d", len(list)))
}

func Imported() tela.Node {
	at, setAt := tela.UseState(time.Second)
	return Button(OnClick(func() {
		setAt.Set(0)
		setAt.Set(at + time.Second) // want stale-set `func(at time.Duration) time.Duration`
	}), Text(at.String()))
}

// Reported without a fix.

func Call() tela.Node {
	name, setName := tela.UseState("")
	return Button(OnClick(func() {
		setName.Set("a")
		setName.Set(strings.ToUpper(name)) // want stale-set `comes after`
	}), Text(name))
}

func OtherVariable(names []string) tela.Node {
	total, setTotal := tela.UseState(0)
	return Button(OnClick(func() {
		sum := 0
		for range names {
			sum++
			setTotal.Set(total + sum) // want stale-set `runs in a loop`
		}
	}), Textf("%d", total))
}

func MayPanic(p *Item) tela.Node {
	list, setList := tela.UseState([]int{1})
	id, setID := tela.UseState(1)
	return Button(OnClick(func() {
		setList.Set(nil)
		setList.Set(list[1:]) // want stale-set `comes after`
		setID.Set(0)
		setID.Set(10 / id)   // want stale-set `comes after`
		setID.Set(id + p.ID) // want stale-set `comes after`
	}), Textf("%d %d", len(list), id))
}

func Commented() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(0)
		setCount.Set( // want stale-set `comes after`
			// One more.
			count + 1)
	}), Textf("%d", count))
}

func Anonymous() tela.Node {
	pos, setPos := tela.UseState(struct{ X, Y int }{})
	return Button(OnClick(func() {
		setPos.Set(struct{ X, Y int }{1, pos.Y})
		setPos.Set(struct{ X, Y int }{pos.X, 1}) // want stale-set `comes after`
	}), Textf("%d", pos.X))
}

// The name of the type means something else there.
func Shadowed() tela.Node {
	form, setForm := tela.UseState(Contact{})
	return Button(OnClick(func() {
		empty := Contact{}
		Contact := form.Name
		setForm.Set(empty)
		setForm.Set(join(form, Contact)) // want stale-set `comes after`
	}), Text(form.Name))
}

func join(f Contact, name string) Contact { return Contact{f.Name + name, f.Email} }

// With the fix, nothing else would use count and it would not compile.
func OnlyUse() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(0)
		setCount.Set(count + 1) // want stale-set `comes after`
	}))
}

// Not reported.

func Single() tela.Node {
	count, setCount := tela.UseState(0)
	other, setOther := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(count + 1)
		setOther.Set(other + count)
	}), Textf("%d", count))
}

func NoRead() tela.Node {
	count, setCount := tela.UseState(0)
	step, _ := tela.UseState(1)
	return Button(OnClick(func() {
		setCount.Set(count + 1)
		setCount.Set(step)
		setCount.Set(step + 1)
	}), Textf("%d", count))
}

type Keys struct {
	K  string
	On bool
	N  int
}

func Exclusive(p Keys) tela.Node {
	k, n := p.K, p.N
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		if n > 3 {
			setCount.Set(count + 1)
		} else if n > 2 {
			setCount.Set(count + 2)
		} else {
			setCount.Set(count + 3)
		}
	}), OnFocus(func() {
		switch k {
		case "a":
			setCount.Set(count + 1)
		case "b":
			setCount.Set(count + 2)
		default:
			setCount.Set(count + 3)
		}
	}), OnBlur(func() {
		if n > 3 {
			setCount.Set(count + 1)
			return
		}
		setCount.Set(count + 2)
	}), Textf("%d", count))
}

// Conditions that cannot both hold.
func ExclusiveIfs(p Keys) tela.Node {
	k, on, n := p.K, p.On, p.N
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		if k == "a" {
			setCount.Set(count + 1)
		}
		if k == "b" {
			setCount.Set(count - 1)
		}
	}), OnFocus(func() {
		if on {
			setCount.Set(count + 1)
		}
		if !on && k != "" {
			setCount.Set(count - 1)
		}
	}), OnBlur(func() {
		if n < 0 {
			setCount.Set(count + 1)
		}
		if n >= 0 {
			setCount.Set(count - 1)
		}
	}), Textf("%d", count))
}

func SameCondition(k string) tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		if k == "a" {
			setCount.Set(count + 1)
		}
		if k != "b" {
			setCount.Set(count - 1) // want stale-set `comes after`
		}
	}), Textf("%d", count))
}

func LeavesTheLoop(items []Item) tela.Node {
	id := len(items)
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		for _, it := range items {
			if it.ID == id {
				setCount.Set(count + 1)
				break
			}
		}
	}), OnFocus(func() {
		for _, it := range items {
			if it.ID != id {
				continue
			}
			setCount.Set(count + 1)
			return
		}
	}), OnBlur(func() {
		for {
			setCount.Set(count + 1)
			panic("once")
		}
	}), Textf("%d", count))
}

func OtherFunctions() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(count + 1)
		time.AfterFunc(time.Second, func() { setCount.Set(count + 2) })
		go func() { setCount.Set(count + 3) }()
		defer setCount.Set(count + 4)
	}), OnBlur(func() { setCount.Set(count + 1) }), Textf("%d", count))
}

// Each handler runs on its own: the loop is around them.
func Handlers(steps []int) tela.Node {
	count, setCount := tela.UseState(0)
	var out []tela.Node
	for _, n := range steps {
		out = append(out, Button(Key(n), OnClick(func() { setCount.Set(count + n) }), Textf("%d", n)))
	}
	return Div(Nodes(out))
}

func ShadowedState() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(1)
		setCount.Update(func(count int) int { return count + 1 })
		{
			count := 3
			setCount.Set(count + 1)
		}
		{
			_, setCount := tela.UseState(0) //tela:ignore hooks -- another Setter of the same name
			setCount.Set(count + 1)
		}
	}), Textf("%d", count))
}

// Putting the old value back is on purpose.
func Rollback(save func() error) tela.Node {
	liked, setLiked := tela.UseState(false)
	return Button(OnClick(func() {
		setLiked.Set(!liked)
		if save() != nil {
			setLiked.Set(liked)
		}
	}), Textf("%v", liked))
}

// The variable is a copy that the handler changes.
func Copy() tela.Node {
	form, setForm := tela.UseState(Contact{})
	count, setCount := tela.UseState(0)
	trimmed, setTrimmed := tela.UseState(Contact{})
	return Button(OnClick(func() {
		form.Name = "a"
		setForm.Set(Contact{Name: form.Name})
		form.Name = "b"
		setForm.Set(Contact{Name: form.Name})
		count++
		setCount.Set(count + 1)
		count++
		setCount.Set(count + 1)
		setTrimmed.Set(Contact{})
		trimmed.Trim()
		setTrimmed.Set(Contact{Name: trimmed.Name})
	}))
}

// A read in a function literal runs later.
func Later() tela.Node {
	run, setRun := tela.UseState(func() {})
	return Button(OnClick(func() {
		setRun.Set(nil)
		setRun.Set(func() { run() })
	}))
}

func Goto() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		if count > 1 {
			setCount.Set(count + 1)
			goto end
		}
		setCount.Set(count + 2)
	end:
	}))
}

func Ignored() tela.Node {
	count, setCount := tela.UseState(0)
	return Button(OnClick(func() {
		setCount.Set(0)
		setCount.Set(count + 1) //tela:ignore stale-set -- on purpose
	}))
}
