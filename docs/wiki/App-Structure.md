# App Structure

Tela asks for no architecture: an app is components, and a small one needs nothing
else. This page is what we recommend when a screen grows. It has three parts, a
model, the state of the screen and the views, and each comes when it is needed.

- [Start with one component](#start-with-one-component)
- [The three parts](#the-three-parts)
- [Where each piece of state goes](#where-each-piece-of-state-goes)
- [Who changes it](#who-changes-it)
- [Files and packages](#files-and-packages)
- [What to test where](#what-to-test-where)
- [Why not MVC or MVVM](#why-not-mvc-or-mvvm)

## Start with one component

State in [`tela.UseState`](Hooks#state-usestate), handlers beside the elements that
use them, one file. Move on to the three parts when one of these happens:

- Several components change the same state, and setters go down through components
  that do not use them.
- A `Build` that lays out a screen also saves files, calls a server and tells the
  user what failed.
- A rule is worth a test of its own.

## The three parts

| Part | What it has | Depends on Tela | Tests |
|---|---|---|---|
| **Model** | The data and its rules | No | `go test` |
| **State** | A hook with what the screen holds, and the actions: change, save, tell | Yes | With the screen |
| **Views** | Components that read the state and call the actions | Yes | [`telatest`](Testing) |

### The model

Plain Go. A change returns the new value and leaves the old one as it was, since a
view may still be showing it: clone a slice before you change it.

```go
type Note struct {
	ID   int
	Text string
}

// Library is every note, and the one that is open.
type Library struct {
	Notes []Note
	Open  int
}

func (l Library) Add(text string) Library {
	id := 1
	for _, n := range l.Notes {
		id = max(id, n.ID+1)
	}
	l.Notes = append(slices.Clone(l.Notes), Note{ID: id, Text: text})
	l.Open = id
	return l
}
```

The rules of what a user writes are part of it too: a `Check` method for
[`kit.UseForm`](Kit#forms-that-check-themselves-useform), which imports only the
small package `form`.

### The state

A hook that returns a struct: the values that the views read, what the actions need
and the actions, as methods. This is where the model meets the disk, the network
and the user.

```go
// Store keeps the library between runs.
type Store interface {
	Save(Library) error
}

type notes struct {
	lib   *tela.Value[Library]
	store Store
	toast kit.ToastHandle
}

func useNotes(start Library, store Store) *notes {
	lib, toast := tela.UseValue(start), kit.UseToast()
	return tela.UseOnce(func() *notes { return &notes{lib, store, toast} })
}

func (n *notes) add(text string) {
	n.lib.Update(func(l Library) Library { return l.Add(text) })
	if err := n.store.Save(n.lib.Latest()); err != nil {
		n.toast.Error("The note was not saved", kit.ToastDescription(err.Error()))
	}
}
```

- An action reads with `Latest`, which has the change it just made; a build reads
  with `Get`.
- The function of an `Update` can run more than once, so it only computes: a random
  identifier or the time is made before it.
- What takes long goes off the UI thread: [`tela.UseAsync` and
  `tela.UseGo`](Hooks#loading-data-useasync-and-usedebounced) in the hook, or a
  goroutine that answers with [`tela.Post`](Hooks#background-work-post).
- The interface is of whoever uses it and has only what it uses. Write one when a
  test or a second implementation needs it; until then, the type itself.
- The state lives as long as the component that calls the hook. One that must
  survive a change of route is called above the `router.Routes`.

### The views

The screen calls the hook and gives the state to its parts. Each part reads what it
shows, so it alone builds when that changes: a note is added here and `Screen`
does not build.

```go
type Screen struct {
	Start Library
	Store Store
}

func (s Screen) Build() tela.Node {
	n := useNotes(s.Start, s.Store)
	return Div(Class("flex h-screen flex-col gap-4 p-6"),
		kit.Button{Text: "New note", OnClick: func() { n.add("New note") }},
		noteList{n},
	)
}

type noteList struct{ notes *notes }

func (l noteList) Build() tela.Node {
	lib := l.notes.lib.Get()
	return Div(Class("flex flex-col gap-2"),
		Map(lib.Notes, func(n Note) tela.Node {
			return P(Key(n.ID), Text(n.Text))
		}))
}
```

The parts of one screen take the state. A component that several screens use takes
plain data and callbacks (`Note`, `OnOpen func()`), and knows of no state.

## Where each piece of state goes

As low as it can be: in the component that uses it, or in the closest one above all
that do.

| What it is | Where |
|---|---|
| Of one component: a menu that is open, the text of a search | `tela.UseState` in it |
| Of a screen: read or changed by several of its parts | The hook of the screen, a `tela.UseValue` |
| Something with many steps that depend on each other | [`tela.UseReducer`](Hooks#state-machines-usereducer), whose reducer is part of the model |
| What the user is writing in a form | [`kit.UseForm`](Kit#forms-that-check-themselves-useform) |
| What a server has | [`web.UseQuery`](Web-Apps), and no copy of it: change it with a mutation and ask again |
| Which screen, which item | [The router](Routing): it is an address, and back and forward work |
| A preference that outlives the program | [`desktop.UseSetting`](Windows-and-Desktop) |
| What can be computed from the rest | Nowhere: compute it in the build, or in a method of the model |
| Used all over the app: the session, the language | A hook at the root, given by a [context](Hooks#context) |

## Who changes it

Data goes down and actions come up. A `tela.Value` can be set from anywhere, so
this is a rule for you to keep: a view calls an action and does not set the values of
the state itself. Then a change has one place to save, to undo, and to look for a bug.
The exception is a control with a `Bind`, whose value is what the user writes.

## Files and packages

One package is enough for most apps; split files by what they are about.

```
notes/
├── main.go         # tela.App, and what is made once: the store
├── library.go      # the model
├── store.go        # the file or the database
├── use_notes.go    # the state of the screen
├── screen.go       # the screen
└── editor.go       # a part of it
```

When the app grows, a package for each thing that it does, and the app on top:

```
cmd/shop/main.go
internal/order/     # the model of orders, and its store
internal/invoice/
internal/ui/        # what the screens share
internal/ordersui/  # the screens of orders
```

- Name a package for what it is about, not for its layer: with `models`, `views` and
  `controllers` one change touches all of them.
- The packages of the model do not import those of the screens, nor Tela. Go allows
  no import cycles, which keeps it so.
- `main` makes the store and the rest, and gives them to the root component as
  fields. There is no container to configure.

## What to test where

- **A rule**, in the model: fast, and with every odd case.
- **What the user does and sees**, in the screen, with a store that a test controls,
  and one that fails too. `telatest` opens no window.

```go
func TestAdd(t *testing.T) {
	before := Library{Notes: []Note{{ID: 4}}}
	after := before.Add("Milk")
	if len(before.Notes) != 1 || after.Open != 5 {
		t.Errorf("before %+v, after %+v", before, after)
	}
}

type fullDisk struct{}

func (fullDisk) Save(Library) error { return errors.New("the disk is full") }

func TestNotSaved(t *testing.T) {
	app := telatest.Mount(t, kit.Toaster{Children: Screen{Store: fullDisk{}}}, telatest.Theme(kit.Theme()))
	app.Click(telatest.ByRole("button", "New note"))
	app.ExpectText("the disk is full")
}
```

The state has no tests of its own: those of the screen go through it.

## Why not MVC or MVVM

- **A controller or a view model for each screen** separates logic from views that
  cannot hold any, or that no test can open. A component holds its state in hooks,
  and a test opens it without a window. One for every screen would mostly forward
  calls; write the hook for the screens that need it.
- **One store for the whole app**, with every change a message, makes local state
  public and adds a type for each change. A reducer is there for the part that is
  worth it.
- **Layers in between** (use cases, repositories that only forward) are functions
  to read on the way to the one that does something.

## Examples

- [`examples/notes`](https://github.com/kuronosu/tela/tree/main/examples/notes): a
  whole desktop app. `desk` is the state of its window, with the actions on notes,
  files and locks in a file each.
- [`examples/chat`](https://github.com/kuronosu/tela/tree/main/examples/chat): a
  model with a reducer, and parts that take small pieces of it.
- [`examples/whiteboard`](https://github.com/kuronosu/tela/tree/main/examples/whiteboard):
  a hook with values and actions, over a model that a server shares.
- [`examples/login`](https://github.com/kuronosu/tela/tree/main/examples/login):
  a form and its rules, with nothing more.
