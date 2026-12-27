package apk

import (
	"cmp"
	"slices"
)

const androidNS = "http://schemas.android.com/apk/res/android"

// The resource ids of the manifest's attributes, from the SDK's public.xml.
// The framework finds an attribute by its id, not by its name.
const (
	attrTheme               = 0x01010000
	attrLabel               = 0x01010001
	attrIcon                = 0x01010002
	attrName                = 0x01010003
	attrDebuggable          = 0x0101000f
	attrExported            = 0x01010010
	attrAuthorities         = 0x01010018
	attrGrantURIPermissions = 0x0101001b
	attrLaunchMode          = 0x0101001d
	attrConfigChanges       = 0x0101001f
	attrMinSDKVersion       = 0x0101020c
	attrVersionCode         = 0x0101021b
	attrVersionName         = 0x0101021c
	attrWindowSoftInputMode = 0x0101022b
	attrTargetSDKVersion    = 0x01010270
	attrRequired            = 0x0101028e
	attrExtractNativeLibs   = 0x010104ea
)

const (
	// themeDayNight is @android:style/Theme.DeviceDefault.DayNight.
	themeDayNight = 0x010302e3
	// launchSingleTask is android:launchMode="singleTask".
	launchSingleTask = 2
	// softInputAdjustResize is android:windowSoftInputMode="adjustResize".
	softInputAdjustResize = 0x10
	// configChanges are the changes that the activity handles without being
	// made again: locale, keyboard, keyboardHidden, navigation,
	// orientation, screenLayout, uiMode, screenSize, smallestScreenSize,
	// density, layoutDirection and fontScale.
	configChanges = 0x0004 | 0x0010 | 0x0020 | 0x0040 | 0x0080 | 0x0100 |
		0x0200 | 0x0400 | 0x0800 | 0x1000 | 0x2000 | 0x40000000
)

// element is a node of the manifest.
type element struct {
	name     string
	attrs    []attribute
	children []element
}

// attribute is an attribute of the android namespace, or of none when its id
// is 0. A string keeps its text; the other types only their data.
type attribute struct {
	id   uint32
	name string
	typ  uint8
	text string
	data uint32
}

func str(id uint32, name, text string) attribute {
	return attribute{id: id, name: name, typ: typeString, text: text}
}

func number(id uint32, name string, typ uint8, data uint32) attribute {
	return attribute{id: id, name: name, typ: typ, data: data}
}

func boolean(id uint32, name string, v bool) attribute {
	var data uint32
	if v {
		data = 0xffffffff
	}
	return number(id, name, typeIntBoolean, data)
}

// manifestTree is the manifest of a's package.
func manifestTree(a *App) element {
	name := func(s string) attribute { return str(attrName, "name", s) }
	exported := func(v bool) attribute { return boolean(attrExported, "exported", v) }

	version, code := a.Version, a.Code
	if version == "" {
		version = "0.1"
	}
	if code == 0 {
		code = 1
	}
	label := a.Name
	if label == "" {
		label = a.ID
	}

	root := element{name: "manifest", attrs: []attribute{
		number(attrVersionCode, "versionCode", typeIntDec, uint32(code)),
		str(attrVersionName, "versionName", version),
		str(0, "package", a.ID),
	}}
	root.children = append(root.children, element{name: "uses-sdk", attrs: []attribute{
		number(attrMinSDKVersion, "minSdkVersion", typeIntDec, minSDK),
		number(attrTargetSDKVersion, "targetSdkVersion", typeIntDec, targetSDK),
	}})
	permissions := []string{"android.permission.INTERNET", "android.permission.ACCESS_NETWORK_STATE"}
	for _, p := range a.Permissions {
		if !slices.Contains(permissions, p) {
			permissions = append(permissions, p)
		}
	}
	for _, p := range permissions {
		root.children = append(root.children, element{name: "uses-permission", attrs: []attribute{name(p)}})
	}
	for i, f := range a.Features {
		if !slices.Contains(a.Features[:i], f) {
			root.children = append(root.children, element{name: "uses-feature", attrs: []attribute{
				name(f), boolean(attrRequired, "required", false),
			}})
		}
	}

	app := element{name: "application", attrs: []attribute{
		number(attrTheme, "theme", typeReference, themeDayNight),
		str(attrLabel, "label", label),
		boolean(attrExtractNativeLibs, "extractNativeLibs", false),
	}}
	if a.Icon != nil {
		app.attrs = append(app.attrs, number(attrIcon, "icon", typeReference, iconID))
	}
	if a.Debuggable {
		app.attrs = append(app.attrs, boolean(attrDebuggable, "debuggable", true))
	}
	app.children = []element{
		{
			name: "activity",
			attrs: []attribute{
				name("dev.telaui.TelaActivity"),
				exported(true),
				number(attrLaunchMode, "launchMode", typeIntDec, launchSingleTask),
				number(attrWindowSoftInputMode, "windowSoftInputMode", typeIntHex, softInputAdjustResize),
				number(attrConfigChanges, "configChanges", typeIntHex, configChanges),
			},
			children: []element{{name: "intent-filter", children: []element{
				{name: "action", attrs: []attribute{name("android.intent.action.MAIN")}},
				{name: "category", attrs: []attribute{name("android.intent.category.LAUNCHER")}},
			}}},
		},
		{name: "provider", attrs: []attribute{
			name("dev.telaui.Files"),
			str(attrAuthorities, "authorities", a.ID+".telaui.files"),
			exported(false),
			boolean(attrGrantURIPermissions, "grantUriPermissions", true),
		}},
		{name: "receiver", attrs: []attribute{name("dev.telaui.Share$Chosen"), exported(false)}},
	}
	root.children = append(root.children, app)
	return root
}

// manifest is the binary AndroidManifest.xml of a's package.
func manifest(a *App) []byte { return encodeXML(manifestTree(a)) }

// encodeXML encodes a tree as the framework's binary XML.
func encodeXML(root element) []byte {
	// The framework reads the attributes of an element expecting them in the
	// order of their ids, those without one last.
	var named []attribute
	var sortAttrs func(e *element)
	sortAttrs = func(e *element) {
		slices.SortStableFunc(e.attrs, func(a, b attribute) int {
			return cmp.Compare(a.id-1, b.id-1) // 0 wraps to the end
		})
		for _, a := range e.attrs {
			if a.id != 0 {
				named = append(named, a)
			}
		}
		for i := range e.children {
			sortAttrs(&e.children[i])
		}
	}
	sortAttrs(&root)

	// The names of the attributes with an id are the first strings, and the
	// resource map gives the id of each by its place.
	slices.SortStableFunc(named, func(a, b attribute) int { return cmp.Compare(a.id, b.id) })
	var strings pool
	var ids []byte
	for _, a := range slices.CompactFunc(named, func(a, b attribute) bool { return a.id == b.id }) {
		strings.add(a.name)
		ids = words(ids, a.id)
	}

	// Each node has the line it comes from and a comment.
	node := words(nil, 1, noString)
	prefix, uri := strings.add("android"), strings.add(androidNS)
	body := chunk(chunkStartNamespace, node, words(nil, prefix, uri))

	var write func(e element)
	write = func(e element) {
		tag := strings.add(e.name)
		ext := words(nil, noString, tag)
		// Where the attributes start, the size of each, their count, and
		// the places of id, class and style, which none of them is.
		for _, v := range []uint16{20, 20, uint16(len(e.attrs)), 0, 0, 0} {
			ext = le.AppendUint16(ext, v)
		}
		for _, a := range e.attrs {
			ns := uint32(noString)
			if a.id != 0 {
				ns = uri
			}
			ext = words(ext, ns, strings.add(a.name))
			if a.typ == typeString {
				i := strings.add(a.text)
				ext = value(words(ext, i), typeString, i)
			} else {
				ext = value(words(ext, noString), a.typ, a.data)
			}
		}
		body = append(body, chunk(chunkStartElement, node, ext)...)
		for _, c := range e.children {
			write(c)
		}
		body = append(body, chunk(chunkEndElement, node, words(nil, noString, tag))...)
	}
	write(root)
	body = append(body, chunk(chunkEndNamespace, node, words(nil, prefix, uri))...)

	head := strings.chunk()
	head = append(head, chunk(chunkResourceMap, nil, ids)...)
	return chunk(chunkXML, nil, append(head, body...))
}
