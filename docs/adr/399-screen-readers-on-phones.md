# ADR-399: Screen readers on phones

Status: Proposed (2026-12-24)

**Decision.** iOS and Android get the tree of ADR-246, as the desktops do. A
phone's reader goes from one stop to the next, so
`internal/platform/internal/reader`, shared by both, makes the stops out of the
tree: their order, what each one says, what is under a finger, the pages of a
scroll, and what changed.

- iOS: a `UIAccessibilityElement` for each node, kept while the node lives:
  VoiceOver holds its place by the object.
- Android: an `AccessibilityNodeProvider`. The Java part (`Access.java`) only
  reads records that Go makes.
- The tree exists while a reader runs. iOS also makes it when somebody asks the
  view for its elements (Voice Control, tests), and drops it 30 s after the last
  question.
- A field is the backend's one text view, to which the element of the focused
  field forwards `UITextInput`.

**Why.** Without it a blind person cannot use a Tela app on a phone.

**What it changes.** No new function in the public API. Contract v36:
the labels `tela.access.*` (mixed, expanded, collapsed, busy, required, invalid,
menu), which an app translates like the others where the system has no words of
its own. Scrolling uses `AccessNode.Scroll` (ADR-387), and the places on the
screen `AccessTree.Bounds` (ADR-417).
