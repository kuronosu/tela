# App Structure

Tela asks for no architecture. This page is what we recommend, and it comes down to
one question: **who owns each piece of data?**

| Who owns it | Where it lives |
|---|---|
| One component: an open dialog, a search box | `tela.UseState` in it |
| The app: a document, notes in a file, a game | [A model and a state](#data-of-the-app) |
| A server or a shared database | [Functions of package `web`](#data-of-a-server), and no copy in the app |

Views come after: they show data and call what changes it. Start with one component
and one file, and take the rest when the app asks for it.

- [Data of the app](#data-of-the-app)
- [Data of a server](#data-of-a-server)
- [Packages, when the app grows](#packages-when-the-app-grows)
- [Where everything else goes](#where-everything-else-goes)
- [The rules](#the-rules)
- [Tests](#tests)
- [Why not MVC or MVVM](#why-not-mvc-or-mvvm)

The code is of one small app, a repair shop: orders come in, and one that is delivered
gets an invoice.

## Data of the app

Do this when several components use the same data, or when a `Build` also saves files
and tells the user what failed.

**The model** is plain Go: the data and its rules. A change returns the new value and
leaves the old one as it was, since a view may still be showing it (clone a slice
before you change it). A rule that can refuse returns an error.

```go
// Shop is everything the shop keeps. The rules that are of orders and invoices
// are here.
type Shop struct {
	Orders   Orders
	Invoices Invoices
}

// Put keeps an order. One that is delivered has an invoice.
func (s Shop) Put(o Order) Shop {
	s.Orders = s.Orders.With(o)
	if o.Status == Delivered {
		s.Invoices = s.Invoices.With(Invoice{Order: o.ID, Client: o.Client, Amount: o.Price})
	}
	return s
}

// Cancel takes out an order, with its invoice. It refuses one that is paid.
func (s Shop) Cancel(id int) (Shop, error) {
	if s.Invoices.Paid(id) {
		return s, errors.New("The client has paid for it.")
	}
	s.Orders, s.Invoices = s.Orders.Without(id), s.Invoices.Void(id)
	return s, nil
}
```

**The state** holds the model in a [`tela.Value`](Hooks#observable-values-usevalue), and
has a method for each thing the user can do. A hook makes it. This is where the model
meets the disk and the user.

```go
// Store keeps the shop between runs.
type Store interface {
	Save(Shop) error
}

// State is the shop on the screen, and what can be done with it.
type State struct {
	shop  *tela.Value[Shop]
	store Store
	toast kit.ToastHandle
}

// Use makes the state. It is a hook: the state lives as long as the component
// that calls it.
func Use(start Shop, store Store) State {
	return State{shop: tela.UseValue(start), store: store, toast: kit.UseToast()}
}

// Get is the shop, for a build.
func (s State) Get() Shop { return s.shop.Get() }

func (s State) Pay(order int) {
	s.change(func(x Shop) (Shop, error) { return x.Pay(order), nil })
}

// Cancel takes out an order, and offers to undo it. It says whether it did.
func (s State) Cancel(o Order) bool {
	ok := s.change(func(x Shop) (Shop, error) { return x.Cancel(o.ID) })
	if ok {
		s.toast.Show("Order canceled", kit.ToastAction("Undo", func() { s.Put(o) }))
	}
	return ok
}

// change is what every action does: change the shop, unless a rule refuses, and
// save it.
func (s State) change(f func(Shop) (Shop, error)) bool {
	next, err := f(s.shop.Latest())
	if err != nil {
		s.toast.Error("That cannot be done", kit.ToastDescription(err.Error()))
		return false
	}
	s.shop.Set(next)
	if err := s.store.Save(next); err != nil {
		s.toast.Error("The shop was not saved", kit.ToastDescription(err.Error()))
	}
	return true
}
```

**The views** get the state as a field, read it with `Get`, and call its methods.

```go
type ListScreen struct{ Shop shop.State }

func (x ListScreen) Build() tela.Node {
	return Div(Class("flex flex-col gap-2 p-6"),
		Map(x.Shop.Get().Invoices, func(i shop.Invoice) tela.Node {
			return Div(Key(i.Order), Class("flex items-center gap-3"),
				P(Textf("%s owes %d", i.Client, i.Amount)),
				kit.Button{Size: kit.Sm, Text: "Paid", Disabled: i.Paid, OnClick: func() { x.Shop.Pay(i.Order) }})
		}))
}
```

- **Data that has rules in common is one model and one state.** An invoice depends on
  its order, so both are in `Shop`, and no part has to tell another of a change. Data
  with nothing in common, such as the settings, has a state of its own.
- **The state is a struct, not a pointer.** Its copies share the Values, and two copies
  are `==`, so a view that gets one is not built again with its parent. For that no
  field may be a func, a slice or a map.
- **A failed save leaves the change on the screen**: it is the user's work. Tell them.
- **Actions run on the UI thread**, so nothing changes the shop between their `Latest`
  and their `Set`. A goroutine gives its result with
  [`tela.Post`](Hooks#background-work-post).
- `main` loads the file and gives it as `Start`. If it cannot be read, stop: with an
  empty shop, the next save would write over it. Write to another file and rename it, so
  that a save never leaves half of one.
- **Undo does the reverse on what there is now**, as putting the order back does. Setting
  the whole `Shop` of before would take back what came after it.
- A small file can be saved in the action, as here. With more to write, `Save` keeps the
  newest version and a goroutine writes it
  ([`store.go` of `examples/notes`](https://github.com/kuronosu/tela/blob/main/examples/notes/store.go)).

## Data of a server

What others can change is not the app's to keep. If the app only reads it, such as the
rates of a currency, [`tela.UseAsync`](Hooks#loading-data-useasync-and-usedebounced) in
the component that shows it is enough, with the client as a field of `App`. For more,
declare what the server does as
functions of [package `web`](Web-Apps), which is for desktop apps too: the handlers run
in the app's own process, or on a server
([`web.SetServer`](Web-Apps#the-desktop-app)). They may call a REST API or a database.

```go
// What the server does. Package server answers.
var (
	AllOrders    = web.Query[web.None, Orders]("orders.all")
	GetOrder     = web.Query[int, Order]("orders.get")
	AddOrder     = web.Mutation[Draft, Order]("orders.add")
	AdvanceOrder = web.Mutation[int, Order]("orders.advance")
	SaveNotes    = web.Mutation[Notes, web.None]("orders.notes")
	CancelOrder  = web.Mutation[int, Order]("orders.cancel")
	RestoreOrder = web.Mutation[Order, web.None]("orders.restore")
	AllInvoices  = web.Query[web.None, Invoices]("invoices.all")
	PayInvoice   = web.Mutation[int, web.None]("invoices.pay")
)

// Changed goes with every mutation: what shows of the shop is asked for again.
var Changed = web.Invalidates(AllOrders, GetOrder, AllInvoices)

// UseAction is a mutation of the shop, whose failure the user is told of.
func UseAction[Req, Resp any](f web.MutationFunc[Req, Resp], problem string, opts ...web.MutationOption) web.MutationResult[Req, Resp] {
	toast := kit.UseToast()
	opts = append(opts, Changed, web.OnSettled(func(_ Resp, err error, _ Req) {
		if err != nil {
			toast.Error(problem, kit.ToastDescription(err.Error()))
		}
	}))
	return web.UseMutation(f, opts...)
}
```

There is no state to write. A view asks for what it shows and says what it does;
`web` shares the answers between views, asks again after a change, and knows what is
loading or failed.

```go
func (ListScreen) Build() tela.Node {
	all := web.UseQuery(shop.AllInvoices, web.None{})
	pay := shop.UseAction(shop.PayInvoice, "The invoice was not marked")
	switch {
	case all.IsPending:
		return P(Class("p-6"), Text("Loading…"))
	case all.Err != nil && all.Data == nil:
		return Div(Class("p-6"), Text(all.Err.Error()), kit.Button{Text: "Try again", OnClick: all.Refetch})
	}
	return Div(Class("flex flex-col gap-2 p-6"),
		Map(all.Data, func(i shop.Invoice) tela.Node {
			return Div(Key(i.Order), Class("flex items-center gap-3"),
				P(Textf("%s owes %d", i.Client, i.Amount)),
				kit.Button{Size: kit.Sm, Text: "Paid", Disabled: i.Paid || pay.IsPending, OnClick: func() { pay.Mutate(i.Order) }})
		}))
}

// advanceButton marks an order with its next status. One that is delivered gets
// its invoice, which the server makes.
type advanceButton struct{ order shop.Order }

func (x advanceButton) Build() tela.Node {
	advance := shop.UseAction(shop.AdvanceOrder, "The order was not marked")
	return kit.Button{Text: "Mark " + string(x.order.Status.Next()), Loading: advance.IsPending,
		OnClick: func() { advance.Mutate(x.order.ID) }}
}
```

- **The screen shows what the server has.** A refusal leaves nothing to take back.
- `Loading: advance.IsPending` also keeps a second click out.
- **What must happen though the user left goes in `web.OnSettled`**, such as a toast with
  Undo; the function given to `Mutate` does not run then. Going to another screen goes
  in that one.
- A form uses `web.UseMutation` itself, and gives the error to
  [`Refuse`](Kit#forms-that-check-themselves-useform), which shows it by the fields.

**The rules between data are the server's.** Its handlers use the same model, which is
plain Go that both sides import:

```go
func cancelOrder(_ context.Context, id int) (o shop.Order, err error) {
	err = change(func(s *shop.Shop) error {
		if o, err = find(*s, id); err != nil {
			return err
		}
		if *s, err = s.Cancel(id); err != nil {
			return web.Errorf(web.Conflict, "%v", err) // another error would not reach the user
		}
		return nil
	})
	return o, err
}
```

Package `server` gives each function its handler in an `init`, with
`shop.CancelOrder.Handle(cancelOrder)`, and has an `Open` that sets what they work on: a
database, or the data of a test.

**A text that saves itself** is sent when the user pauses, and when they leave:

```go
// notes is a text that is saved when the user pauses, and when they leave.
type notes struct{ order shop.Order }

func (x notes) Build() tela.Node {
	save := shop.UseAction(shop.SaveNotes, "The notes were not saved",
		web.Optimistic(shop.GetOrder, func(o shop.Order, _ int, n shop.Notes) shop.Order {
			if o.ID == n.Order {
				o.Notes = n.Text // so that they are there if the user comes back at once
			}
			return o
		}))
	text, sent := tela.UseValue(x.order.Notes), tela.UseRef(x.order.Notes)
	send := func() {
		before, now := sent.Current, text.Latest()
		if now == before {
			return
		}
		sent.Current = now
		save.Mutate(shop.Notes{Order: x.order.ID, Text: now}, func(_ web.None, err error) {
			if err != nil && sent.Current == now {
				sent.Current = before // the next pause, or leaving, sends it again
			}
		})
	}
	tela.UseEffectDo(send, tela.UseDebounced(text.Get(), time.Second))
	tela.UseMount(func() func() { return send })
	return kit.Textarea{AriaLabel: "Notes", Bind: text}
}
```

With data of the app it is the same component, with an action of the state in place of
the mutation. Closing the program does not wait for a request that is out.

Package `web` adds about 4 MB to a desktop program.

## Packages, when the app grows

One package is right for most apps, with files named for their subject. When there are
so many that you look for them by a prefix, make a package for the data, and one for the
screens of each thing the app does:

```
workshop/
├── main.go      # opens the store or the server, and tela.Main
├── app.go       # what surrounds the screens: the menu, the routes
├── shop/        # the data: model, and state.go or api.go
├── orders/      # screens
├── invoices/    # screens
├── ui/          # what several screens show: takes data and callbacks
└── server/      # the handlers, when there are
```

Screens import the data and never each other; the data imports no screen. Only
`app.go` knows them all:

```go
// App has the data, which lasts as long as the window. What is of the screens is
// below it: the address, what is open, what is half written.
type App struct {
	Start shop.Shop
	Store shop.Store
}

func (a App) Build() tela.Node {
	s := shop.Use(a.Start, a.Store)
	return router.Router{Children: screens{s}}
}

func (x screens) Build() tela.Node {
	return Div(Class("flex h-screen flex-col"),
		menu{x.shop},
		router.Routes(
			router.Route{Path: "/", Element: orders.ListScreen{Shop: x.shop}},
			router.Route{Path: "/orders/:id", Element: orders.OrderScreen{Shop: x.shop}},
			router.Route{Path: "/invoices", Element: invoices.ListScreen{Shop: x.shop}},
		))
}
```

- `main` puts a `kit.Toaster` around `App`, since the state uses it.
- A state lives as long as the component that calls its hook. Here it is above the
  router, so the data stays whatever the screens do.
- When a screen of one package needs a part of another, `app.go` passes it, as a field of
  type `tela.Component`.
- When the data grows apart, so do its packages: `shop` and `staff`, each with its
  rules.
- The views import `h` with a dot, so a type of their package cannot have the name of an
  element or a prop (`Label`, `Section`, `Rows`). The compiler says so.

## Where everything else goes

| What it is | Where |
|---|---|
| What the user is writing in a form | [`kit.UseForm`](Kit#forms-that-check-themselves-useform), in the form; its `Check` is part of the model |
| Which screen, which item | [The router](Routing): it is an address, and back works |
| A preference | [`desktop.UseSetting`](Windows-and-Desktop) |
| What can be computed from the rest | Nowhere: a method of the model |
| Who signed in | A `tela.UseState` in `App`: with nobody, it returns the sign-in screen. The router gets the user as its key, `tela.WithKey(router.Router{...}, user.ID)`, so the screens start again for another and the data stays; with a server, sign in and out with [`web.Resets()`](Web-Apps) |
| The time | An interface with a `Now()`, a field of `App` and of the state, so that a test has its own; the model takes a `time.Time`. What shows it asks `Now()` in its build, and a [`tela.UseInterval`](Hooks#periodic-and-background-work-useinterval-usetimeout-and-usego) that changes a state of it builds it again |
| What nearly every component uses | A [context](Hooks#context) |
| Steps that depend on each other | [`tela.UseReducer`](Hooks#state-machines-usereducer), in the component that has them |
| A connection or an engine | A plain Go type that runs in `tela.UseGo` and sets Values |

## The rules

1. **A view calls an action; it does not set a Value that it was given.** So each
   change has one place to save and to look for a bug. A control with a `Bind` is the
   exception.
2. **`Get` in a build, `Latest` in an action.** `Get` subscribes the component; `Latest`
   has the change that was just made.
3. **The page of one item has its key**, or it keeps the text and the dialogs of the item
   before. A route with an `:id` keeps its component, so the screen returns a page with
   the key; nothing inside needs another:

   ```go
   func (x OrderScreen) Build() tela.Node {
   	id, _ := strconv.Atoi(router.UseParams()["id"])
   	return tela.WithKey(orderPage{x.Shop, id}, id)
   }
   ```

4. **Files and packages are named for their subject**, not `models`, `views` and
   `controllers`: one change would touch all three.

## Tests

The rules, in the model, with `go test`:

```go
func TestCancel(t *testing.T) {
	s := Shop{}.Put(Order{ID: 1, Status: Delivered})
	if after, err := s.Cancel(1); err != nil || len(after.Orders)+len(after.Invoices) != 0 {
		t.Errorf("Cancel = %+v, %v", after, err)
	}
	if after, err := s.Pay(1).Cancel(1); err == nil || len(after.Orders) != 1 {
		t.Errorf("Cancel of a paid order = %+v, %v", after, err)
	}
}
```

What the user does and sees, with [`telatest`](Testing), which opens no window. Each test
has its own data and store, and one of them fails. With `desktop.UseSetting`, call
[`telatest.TempDesktopDirs`](Testing) first, so that no test touches your settings:

```go
// disk is a store in memory, which can be full.
type disk struct{ full bool }

func (d disk) Save(shop.Shop) error {
	if d.full {
		return errors.New("the disk is full")
	}
	return nil
}

func open(t *testing.T, s shop.Shop, d disk) *telatest.App {
	return telatest.Mount(t, kit.Toaster{Children: App{Start: s, Store: d}}, telatest.Theme(kit.Theme()), telatest.Size(900, 640))
}

func TestDiskFull(t *testing.T) {
	app := open(t, bike(), disk{full: true})
	app.Click(button("Ana: Bike"))
	app.Click(button("Mark Delivered"))
	app.ExpectText("the disk is full")
}
```

`bike` is a shop with an order, and `button(name)` is `telatest.ByRole("button", name)`.
With a server, `open` calls `server.Open` and mounts `web.WithFakes(root, fakes...)`,
where a fake is a function that fails: `shop.AdvanceOrder.Fake(...)`. A state has no tests
of its own: those of the screens go through it.

## Why not MVC or MVVM

- **A controller or a view model for each screen** keeps logic out of views that no test
  can open, and splits data that several screens share. `telatest` opens views, and a
  state is for the data, not for a screen.
- **One store with messages** needs a type for each change, and has effects apart from
  what causes them.
- **Layers that forward** (use cases, repositories over one client) are functions to read
  on the way to the one that does something.

## Examples

- [`examples/login`](https://github.com/kuronosu/tela/tree/main/examples/login): one
  screen, a form and its rules.
- [`examples/settings`](https://github.com/kuronosu/tela/tree/main/examples/settings): a
  state with what is edited and what is saved, and a component for each section.
- [`examples/dashboard`](https://github.com/kuronosu/tela/tree/main/examples/dashboard): a
  model shown as a table and as a board, and small states for what the screen shares.
- [`examples/chat`](https://github.com/kuronosu/tela/tree/main/examples/chat): a model
  with a reducer.
- [`examples/notes`](https://github.com/kuronosu/tela/tree/main/examples/notes): a whole
  desktop app that owns its data, with a state for the notes and others for files, locks
  and the window.
- [`examples/whiteboard`](https://github.com/kuronosu/tela/tree/main/examples/whiteboard):
  data shared through a server, as it changes.
