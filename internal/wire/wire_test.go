package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type level int

func (l level) MarshalText() ([]byte, error) { return []byte([]string{"low", "high"}[l]), nil }
func (l *level) UnmarshalText(b []byte) error {
	switch string(b) {
	case "low":
		*l = 0
	case "high":
		*l = 1
	default:
		return errors.New("no such level")
	}
	return nil
}

type point struct{ X, Y int }

// pair writes itself as an array, with methods on the pointer.
type pair struct{ a, b int }

func (p *pair) MarshalJSON() ([]byte, error) { return json.Marshal([]int{p.a, p.b}) }
func (p *pair) UnmarshalJSON(b []byte) error {
	var l [2]int
	err := json.Unmarshal(b, &l)
	p.a, p.b = l[0], l[1]
	return err
}

type half int

func (h half) MarshalText() ([]byte, error) { return []byte("half"), nil }

type inner struct {
	Deep   string `json:"deep"`
	Shadow int
}

type Meta struct{ Author, Shadow string }

type tree struct {
	Name     string
	Children []*tree `json:",omitempty"`
}

type everything struct {
	inner
	*Meta
	Shadow  bool
	B       bool
	I       int
	I8      int8
	I64     int64
	U64     uint64
	F       float64
	F32     float32
	S       string
	Bytes   []byte
	Array   [3]uint8
	List    []point
	Strs    []string
	Map     map[string]point
	Ints    map[int]string
	Levels  map[level]int
	Ptr     *int
	Any     any
	When    time.Time
	Took    time.Duration
	Level   level
	Addr    netip.Addr
	Big     *big.Int
	Tree    *tree
	Renamed string    `json:"other-name"`
	Skipped string    `json:"-"`
	Empty   []int     `json:"empty,omitempty"`
	Zero    time.Time `json:"zero,omitzero"`
	EmptyS  *point    `json:",omitempty"`
}

func full() everything {
	n := 42
	return everything{
		inner: inner{Deep: "down", Shadow: 1}, Meta: &Meta{Author: "Ana", Shadow: "hidden"}, Shadow: true,
		B: true, I: -7, I8: -128, I64: math.MinInt64, U64: math.MaxUint64,
		F: 1e-9, F32: 0.1, S: "é \"quoted\" \\ \n\t\x01 😀 <script>", Bytes: []byte{0, 255, 3},
		Array: [3]uint8{1, 2, 3}, List: []point{{1, 2}, {3, 4}}, Strs: []string{},
		Map: map[string]point{"b": {1, 0}, "a": {}}, Ints: map[int]string{10: "x", 9: "y"}, Levels: map[level]int{1: 5},
		Ptr: &n, Any: map[string]any{"k": []any{1.5, "s", nil, true}}, When: time.Date(2026, 12, 23, 10, 0, 0, 5, time.UTC),
		Took: time.Second, Level: 1, Addr: netip.MustParseAddr("10.0.0.1"), Big: new(big.Int).Lsh(big.NewInt(1), 80),
		Tree: &tree{Name: "root", Children: []*tree{{Name: "leaf"}, nil}}, Renamed: "r",
	}
}

// jsonOf is encoding/json's text with '<' escaped, as Marshal writes it.
func jsonOf(t testing.TB, v any) string {
	t.Helper()
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(strings.TrimSpace(b.String()), "<", `\u003c`)
}

func TestSameAsEncodingJSON(t *testing.T) {
	f := full()
	for _, v := range []any{
		nil, true, 0, -1, "x", "", []int(nil), []int{}, map[string]int(nil), map[string]int{}, [0]int{},
		f, &f, everything{}, []everything{f, {}}, struct{}{}, []byte(nil), []byte{},
		1.0, 1e20, 1e21, 1e-6, 1e-7, 123456789.125, float32(3.4e38), math.Copysign(0, -1), math.MaxFloat64, math.SmallestNonzeroFloat64,
		time.Hour, level(1), &pair{1, 2}, []*pair{{3, 4}, nil}, struct{ A, B any }{A: 1},
	} {
		got, err := Marshal(v)
		if err != nil {
			t.Errorf("%T: %v", v, err)
			continue
		}
		if want := jsonOf(t, v); string(got) != want {
			t.Errorf("%T:\n got %s\nwant %s", v, got, want)
		}
		if v == nil {
			continue
		}
		mine, theirs := reflect.New(reflect.TypeOf(v)), reflect.New(reflect.TypeOf(v))
		if err := Unmarshal(got, mine.Interface()); err != nil {
			t.Errorf("%s: %v", got, err)
			continue
		}
		if err := json.Unmarshal(got, theirs.Interface()); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(mine.Interface(), theirs.Interface()) {
			t.Errorf("%s is read as\n %+v\nand by encoding/json as\n %+v", got, mine.Elem(), theirs.Elem())
		}
	}
}

// A field named "-", with a tag that linters take for a mistake.
func TestFieldNamedDash(t *testing.T) {
	typ := reflect.StructOf([]reflect.StructField{{Name: "Dash", Type: reflect.TypeFor[string](), Tag: `json:"-,"`}})
	v, back := reflect.New(typ), reflect.New(typ)
	v.Elem().Field(0).SetString("d")
	got, err := Marshal(v.Interface())
	if want := jsonOf(t, v.Interface()); err != nil || string(got) != want {
		t.Errorf("%s, %v; want %s", got, err, want)
	}
	if err := Unmarshal(got, back.Interface()); err != nil || back.Elem().Field(0).String() != "d" {
		t.Errorf("read as %+v, %v", back.Elem(), err)
	}
}

func TestRoundTrip(t *testing.T) {
	f := full()
	var g everything
	b, err := Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	// What encoding/json leaves out too: "-", and names that an outer field has.
	f.Skipped, f.inner.Shadow, f.Meta.Shadow = "", 0, ""
	if !reflect.DeepEqual(f, g) {
		t.Errorf("got  %+v\nwant %+v", g, f)
	}

	// What encoding/json does not bring back, or refuses.
	type odd struct {
		F  []float64
		F3 float32
		P  pair // not addressable, with methods on the pointer
		H  half // half of a pair of methods: its kind
		M  map[string]pair
	}
	in := odd{F: []float64{math.Inf(1), math.Inf(-1), 0.5}, F3: float32(math.Inf(1)), P: pair{1, 2}, H: 7, M: map[string]pair{"a": {3, 4}}}
	b, err = Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out odd
	if err := Unmarshal(b, &out); err != nil || !reflect.DeepEqual(in, out) {
		t.Errorf("%s gives %+v, %v", b, out, err)
	}
	var nan float64
	if err := Unmarshal([]byte(`"NaN"`), &nan); err != nil || !math.IsNaN(nan) {
		t.Errorf("NaN is %v, %v", nan, err)
	}
}

// Equal values have equal texts: a cache key and an ETag are made of them.
func TestDeterministic(t *testing.T) {
	m := map[string]int{}
	for i := range 50 {
		m[strings.Repeat("k", i)] = i
	}
	first, _ := Marshal(m)
	for range 20 {
		if b, _ := Marshal(m); !bytes.Equal(b, first) {
			t.Fatal("the text of a map changes")
		}
	}
}

func TestUnmarshalErrors(t *testing.T) {
	deep := strings.Repeat("[", 100_000)
	for _, c := range []struct {
		in   string
		into any
		want string // part of the error
	}{
		{``, new(int), "ends early"},
		{`{"X":1`, new(point), "ends early"},
		{`{"X":"a"}`, new(point), ".X: a string where a int goes"},
		{`[{"X":1},{"X":[]}]`, new([]point), "[1].X: an array where a int goes"},
		{`{"a":{"X":true}}`, new(map[string]point), `["a"].X: a boolean`},
		{`300`, new(int8), "does not fit"},
		{`-1`, new(uint), "does not fit"},
		{`1.5`, new(int), "does not fit"},
		{`1e999`, new(float64), "does not fit"},
		{`"x"`, new(float64), "a string where a float64 goes"},
		{`01`, new(int), "invalid JSON"},
		{`1 2`, new(int), "invalid JSON"},
		{`{"X":1,}`, new(point), "a name"},
		{`{X:1}`, new(point), "a name"},
		{`[1 2]`, new([]int), "a comma"},
		{`[1,2,3]`, new([2]int), "more values"},
		{`"\x"`, new(string), "an escape"},
		{"\"a\nb\"", new(string), "string"},
		{`"\u12"`, new(string), "hexadecimal"},
		{`"abc`, new(string), "ends early"},
		{`"abc\`, new(string), "ends early"},
		{`"*"`, new([]byte), "base64"},
		{`"middle"`, new(level), "no such level"},
		{`3`, new(level), "a number where a wire.level goes"},
		{`{"x":1}`, new(map[int]int), `the key "x" is not a int`},
		{`nul`, new(*int), "invalid JSON"},
		{`tru`, new(bool), "a boolean where"},
		{deep, new(any), "nested"},
		{deep, new(struct{}), "an array where"},
		{`{"unknown":` + deep, new(point), "nested"},
		{`[[1]]`, new([]error), "cannot be received"},
	} {
		err := Unmarshal([]byte(c.in), c.into)
		in := c.in[:min(len(c.in), 40)]
		if err == nil {
			t.Errorf("%s into %T: no error, got %v", in, c.into, reflect.ValueOf(c.into).Elem())
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s into %T: %q does not say %q", in, c.into, err, c.want)
		}
	}
	if err := Unmarshal([]byte("1"), 1); err == nil {
		t.Error("a value that is no pointer was taken")
	}
}

// Another version of the program: fields it does not know are skipped, and
// null and missing ones leave the zero value.
func TestOtherVersions(t *testing.T) {
	var p struct {
		X   int
		Old *int
		L   []int
	}
	err := Unmarshal([]byte(` { "New" : {"a":[1,{"b":null}], "s":"\u00e9\"}"} , "X" : 3 , "Old":null, "X": 4 } `), &p)
	if err != nil || p.X != 4 || p.Old != nil || p.L != nil {
		t.Errorf("%+v, %v", p, err)
	}
}

func TestMarshalErrors(t *testing.T) {
	loop := &tree{Name: "loop"}
	loop.Children = []*tree{loop}
	for _, c := range []struct {
		v    any
		want string
	}{
		{func() {}, "cannot be sent"},
		{struct{ C chan int }{make(chan int)}, ".C: a chan int cannot be sent"},
		{[]any{1, struct{ F func() }{}}, "[1].F: a func() cannot be sent"},
		{map[point]int{{}: 1}, "keys of type wire.point"},
		{loop, "1000 levels"},
	} {
		if _, err := Marshal(c.v); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%T: %v does not say %q", c.v, err, c.want)
		}
	}
}

func TestCheck(t *testing.T) {
	type secret struct{ id int }
	type hidden struct {
		*inner
		N int
	}
	for _, c := range []struct {
		t    reflect.Type
		want string // "" when the type can cross
	}{
		{reflect.TypeFor[everything](), ""},
		{reflect.TypeFor[struct{}](), ""},
		{reflect.TypeFor[any](), ""},
		{reflect.TypeFor[tree](), ""},
		{reflect.TypeFor[pair](), ""},
		{reflect.TypeFor[map[time.Time]netip.Addr](), ""},
		{reflect.TypeFor[struct{ OnClick func() }](), "OnClick is a func, which cannot be sent"},
		{reflect.TypeFor[struct {
			OnClick func() `json:"-"`
		}](), ""},
		{reflect.TypeFor[[]struct{ C chan int }](), ".C is a chan"},
		{reflect.TypeFor[struct{ Err error }](), "return a *web.Error"},
		{reflect.TypeFor[secret](), "wire.secret has no exported fields"},
		{reflect.TypeFor[map[string]secret](), "no exported fields"},
		{reflect.TypeFor[map[point]int](), "keys of type wire.point"},
		{reflect.TypeFor[hidden](), "embed the struct itself"},
	} {
		err := Check(c.t)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.t, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v does not say %q", c.t, err, c.want)
		}
	}
	_ = secret{}.id
}

func TestLost(t *testing.T) {
	type note struct {
		Title string
		draft bool
		skip  int `json:"-"`
	}
	for _, c := range []struct {
		v    any
		want string
	}{
		{nil, ""},
		{note{Title: "a", skip: 3}, ""},
		{note{draft: true}, "wire.note.draft"},
		{&note{draft: true}, "wire.note.draft"},
		{[]note{{}, {draft: true}}, "[]wire.note[1].draft"},
		{struct{ Notes map[string]*note }{map[string]*note{"a": {draft: true}}}, ".Notes[a].draft"},
		{time.Now(), ""},
		{struct{ When time.Time }{time.Now()}, ""},
	} {
		if got := Lost(c.v); got != c.want && (c.want == "" || !strings.HasSuffix(got, c.want)) {
			t.Errorf("%+v: %q, want %q", c.v, got, c.want)
		}
	}
}

// The structs of the other tests, read and written as encoding/json does,
// whatever the text.
// The names of an object come in any order, spaced and escaped as they like,
// more than once or not at all; Marshal's own order is only faster.
func TestFieldOrder(t *testing.T) {
	type in struct{ P, Q int }
	type all struct {
		A   int
		Bee string `json:"b\u00e9 <x>,omitempty"`
		C   *in    `json:",omitzero"`
		D   in
		E   []in
		F   [2]int
		AA  int
	}
	want := all{1, "s", &in{2, 3}, in{4, 5}, []in{{6, 7}, {8, 9}}, [2]int{10, 11}, 12}
	parts := []string{`"A":1`, `"b\u00e9 \u003cx>":"s"`, `"C":{"P":2,"Q":3}`, `"D":{"Q":5,"P":4}`, `"E":[{"P":6,"Q":7},{"Q":9,"P":8}]`, `"F":[10,11]`, `"AA":12`}
	check := func(text string, want all) {
		t.Helper()
		var got all
		if err := Unmarshal([]byte(text), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s\nis read as %+v, %v", text, got, err)
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		p := slices.Clone(parts)
		if r.IntN(2) == 0 {
			r.Shuffle(len(p), func(i, j int) { p[i], p[j] = p[j], p[i] })
		}
		for range r.IntN(3) { // what this version does not know
			p = slices.Insert(p, r.IntN(len(p)+1), []string{`"Z":{"A":[7]}`, `"":null`, `"a":9`, `"AAA":9`}[r.IntN(4)])
		}
		text := strings.Join(p, ",")
		if r.IntN(2) == 0 {
			text = strings.NewReplacer(`":`, "\" :\n", ",", " ,\t").Replace(text)
		}
		if r.IntN(2) == 0 {
			text = strings.ReplaceAll(strings.ReplaceAll(text, `"A"`, `"\u0041"`), `\u003c`, "<")
		}
		check("{"+text+"}", want)
	}
	check(`{"D":{"P":4}}`, all{D: in{P: 4}})
	check(`{"AA":12,"A":1}`, all{A: 1, AA: 12})
	// Twice: the last one, whole.
	check(`{"A":7,"A":1,"D":{"P":9},"D":{"Q":5},"C":{"P":1},"C":{"Q":2},"E":[{"P":1},{"P":1}],"E":[{"Q":1}],"F":[1,1],"F":[2]}`,
		all{A: 1, D: in{Q: 5}, C: &in{Q: 2}, E: []in{{Q: 1}}, F: [2]int{2}})
	check(`{"C":{"P":1},"C":null,"E":[],"b\u00e9 <x>":"x","b\u00e9 <x>":null}`, all{E: []in{}})

	// A slice that has elements gets new ones: another value may have the old.
	old := []in{{1, 1}, {2, 2}}
	got := old
	if err := Unmarshal([]byte(`[{"P":3}]`), &got); err != nil || !reflect.DeepEqual(got, []in{{P: 3}}) || old[0].P != 1 {
		t.Errorf("%v, %v, and what it had is %v", got, err, old)
	}
}

// Types that contain each other, seen first by several goroutines at once.
func TestInfosAtOnce(t *testing.T) {
	type b struct {
		Up  any
		Has []struct{ Next *tree }
	}
	type a struct {
		B    *b
		Self []*b
		M    map[string]b
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			got, err := Marshal(a{B: &b{Has: []struct{ Next *tree }{{&tree{Name: "x"}}}}, M: map[string]b{"k": {}}})
			if want := `{"B":{"Up":null,"Has":[{"Next":{"Name":"x"}}]},"Self":null,"M":{"k":{"Up":null,"Has":null}}}`; err != nil || string(got) != want {
				t.Errorf("%s, %v", got, err)
			}
		})
	}
	wg.Wait()
}

func FuzzUnmarshal(f *testing.F) {
	b, _ := Marshal(full())
	f.Add(string(b))
	for _, s := range []string{`null`, `{"X":1}`, `[1,"a",null,{}]`, `"\ud83d\ude00\ud83d"`, `"\u003c"`, `-0`, `1E+2`, "\"\xff\"", `{"a":{"b":[[]]}}`, ` [ ] `} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var mine, theirs any
		err, std := Unmarshal([]byte(s), &mine), json.Unmarshal([]byte(s), &theirs)
		if (err == nil) != (std == nil) {
			if err != nil && strings.Contains(err.Error(), "1000 levels") {
				return
			}
			t.Fatalf("%q: %v, encoding/json: %v", s, err, std)
		}
		if err == nil {
			if !reflect.DeepEqual(mine, theirs) {
				t.Fatalf("%q is %#v, encoding/json: %#v", s, mine, theirs)
			}
			out, err := Marshal(mine)
			if err != nil {
				t.Fatal(err)
			}
			var again any
			if err := Unmarshal(out, &again); err != nil || !reflect.DeepEqual(mine, again) {
				t.Fatalf("%q written as %s is %#v (%v)", s, out, again, err)
			}
			c, err := compact(nil, []byte(s))
			if err != nil {
				t.Fatal(err)
			}
			var std bytes.Buffer
			if json.Compact(&std, []byte(s)); std.String() != string(c) {
				t.Fatalf("%q compacts to %s, encoding/json: %s", s, c, std.String())
			}
		} else if Valid([]byte(s)) == nil && !strings.Contains(err.Error(), "fit") {
			t.Fatalf("%q is valid and gives %v", s, err)
		}
		_ = Unmarshal([]byte(s), new(everything)) // must not panic
	})
}

func BenchmarkMarshal(b *testing.B) {
	l := make([]point, 1000)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Marshal(l); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUnmarshal(b *testing.B) {
	data, _ := Marshal(make([]point, 1000))
	b.ReportAllocs()
	for b.Loop() {
		var l []point
		if err := Unmarshal(data, &l); err != nil {
			b.Fatal(err)
		}
	}
}
