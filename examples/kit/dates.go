package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/kit"
)

// The pages of the dates: Calendar, RangeCalendar, DatePicker and
// DateRangePicker. The stages are written with tr: English here, Spanish and
// Arabic in the catalogs.

// today is the day the gallery draws as today: a fixed one, so that a
// screenshot of the gallery is the same every day. An app leaves Today
// alone and gets the current day.
var today = aria.Date{Year: 2026, Month: time.October, Day: 25}

// long writes a date in the locale's full style ("Sunday, October 25, 2026")
// and short in its medium one ("Oct 25, 2026"); f is the page's formatter and
// tr its texts.
func long(f i18n.Formatter, tr trFunc, d aria.Date) string {
	if d.IsZero() {
		return tr("dates.none", "none")
	}
	return f.Date(d.Time(nil), i18n.Full)
}

func short(f i18n.Formatter, d aria.Date) string { return f.Date(d.Time(nil), i18n.Medium) }

func weekend(d aria.Date) bool { return d.Weekday() == time.Saturday || d.Weekday() == time.Sunday }

// wide makes a demo take both columns of the grid.
func wide(n tela.Node) tela.Node { return Div(Class("xl:col-span-2"), n) }

func calendarPage() tela.Node {
	f := i18n.UseFormatter()
	tr := trFor(f)
	k := kitTextFor(f)
	day, setDay := tela.UseState(aria.Date{Year: 2026, Month: time.October, Day: 28})
	slot, setSlot := tela.UseState(aria.Date{})
	return grid(
		demo(tr("calendar.singleDateDemo", "Single date"), tr("calendar.singleDateNote", "One tab stop; the arrows move over the days, Page Up and Down over the months (a year with Shift), Home and End to the ends of the week."), colStart,
			kit.Calendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Value: &day, OnValueChange: setDay.Set, Class: "rounded-md border border-border", AriaLabel: tr("calendar.date", "Date")},
			readout(tr("calendar.selected", "Selected: {date}", "date", long(f, tr, day)))),
		demo(tr("calendar.limitsDemo", "Limits"), tr("calendar.limitsNote", "Min, Max and IsDateUnavailable: out-of-range and unavailable dates are dimmed and cannot be chosen."), colStart,
			kit.Calendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Min: today, Max: today.AddDays(45), IsDateUnavailable: weekend, Value: &slot, OnValueChange: setSlot.Set,
				Class: "rounded-md border border-border", AriaLabel: tr("calendar.appointment", "Appointment")},
			readout(tr("calendar.appointmentIs", "Appointment: {date}", "date", long(f, tr, slot)))),
		wide(demo(tr("calendar.twoMonthsDemo", "Two months"), tr("calendar.twoMonthsNote", "VisibleMonths 2 with FixedWeeks (six rows each, so the height does not change) and HideOutsideDays."), "",
			kit.Calendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, VisibleMonths: 2, FixedWeeks: true, HideOutsideDays: true, DefaultValue: aria.Date{Year: 2026, Month: time.November, Day: 5},
				Class: "rounded-md border border-border", AriaLabel: tr("calendar.twoMonths", "Two months")})),
		wide(demo(tr("calendar.localesDemo", "Locales"), tr("calendar.localesNote", "Names, digits, the first weekday and the direction come from the locale: Spanish starts on Monday, Arabic is right to left."), rowTop,
			Fragment(localeCalendars()...))),
		demo(tr("calendar.readOnlyAndDisabledDemo", "Read-only and disabled"), tr("calendar.readOnlyAndDisabledNote", "ReadOnly keeps the dates focusable but not selectable."), rowTop,
			kit.Calendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, ReadOnly: true, DefaultValue: today, Class: "rounded-md border border-border", AriaLabel: tr("calendar.readOnly", "Read-only")},
			kit.Calendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Disabled: true, Class: "rounded-md border border-border", AriaLabel: tr("calendar.disabled", "Disabled")}),
	)
}

// localeCalendars are the Calendar page's calendars in locales of their own,
// whatever the language of the window is.
func localeCalendars() []tela.Child {
	es, ja, ar := kitTextFor(i18n.For("es")), kitTextFor(i18n.For("ja")), kitTextFor(i18n.For("ar"))
	return []tela.Child{
		kit.Calendar{PreviousLabel: es.Previous, NextLabel: es.Next, Today: today, Locale: "es", Class: "rounded-md border border-border", AriaLabel: "Fecha"},
		kit.Calendar{PreviousLabel: ja.Previous, NextLabel: ja.Next, Today: today, Locale: "ja", Class: "rounded-md border border-border", AriaLabel: "日付"},
		kit.Calendar{PreviousLabel: ar.Previous, NextLabel: ar.Next, NarrowWeekdays: true, Today: today, Locale: "ar-EG", Class: "rounded-md border border-border", AriaLabel: "التاريخ"},
	}
}

func rangeCalendarPage() tela.Node {
	f := i18n.UseFormatter()
	tr := trFor(f)
	k := kitTextFor(f)
	stay, setStay := tela.UseState(aria.DateRange{Start: aria.Date{Year: 2026, Month: time.October, Day: 27}, End: aria.Date{Year: 2026, Month: time.November, Day: 3}})
	preset := func(r aria.DateRange) func() { return func() { setStay.Set(r) } }
	return grid(
		wide(demo(tr("range.twoMonthsDemo", "Two months"), tr("range.twoMonthsNote", "The first press anchors the range, the pointer or the focus previews it, the second completes it; Escape cancels an anchored range."), colStart,
			kit.RangeCalendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, VisibleMonths: 2, Value: &stay, OnValueChange: setStay.Set, Class: "rounded-md border border-border", AriaLabel: tr("range.stay", "Stay")},
			readout(rangeText(f, tr, stay)),
			Div(Class("flex flex-wrap gap-2"),
				kit.Button{Variant: kit.Outline, Size: kit.Sm, OnClick: preset(aria.DateRange{Start: today, End: today.AddDays(6)}), Children: Text(tr("range.next7", "Next 7 days"))},
				kit.Button{Variant: kit.Outline, Size: kit.Sm, OnClick: preset(aria.DateRange{Start: aria.Date{Year: 2026, Month: time.November, Day: 1}, End: aria.Date{Year: 2026, Month: time.November, Day: 30}}), Children: Text(tr("range.november", "November"))},
				kit.Button{Variant: kit.Ghost, Size: kit.Sm, OnClick: preset(aria.DateRange{}), Children: Text(tr("range.clear", "Clear"))}))),
		demo(tr("range.limitsDemo", "Limits"), tr("range.limitsNote", "Dates before today and the weekends cannot be chosen, and a range cannot cross an unavailable date."), "",
			kit.RangeCalendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Min: today, IsDateUnavailable: weekend, Class: "rounded-md border border-border", AriaLabel: tr("range.weekdays", "Weekdays")}),
		demo(tr("range.nonContiguousDemo", "Non-contiguous"), tr("range.nonContiguousNote", "AllowsNonContiguousRanges lets a range cross unavailable dates."), "",
			kit.RangeCalendar{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Min: today, IsDateUnavailable: weekend, AllowsNonContiguousRanges: true,
				DefaultValue: aria.DateRange{Start: aria.Date{Year: 2026, Month: time.October, Day: 27}, End: aria.Date{Year: 2026, Month: time.October, Day: 30}},
				Class:        "rounded-md border border-border", AriaLabel: tr("range.anyDays", "Any days")}),
	)
}

func rangeText(f i18n.Formatter, tr trFunc, r aria.DateRange) string {
	if r.IsZero() {
		return tr("range.noDates", "No dates chosen.")
	}
	return tr("range.fromTo", "From {start} to {end}", "start", short(f, r.Start), "end", short(f, r.End))
}

func datePickerPage() tela.Node {
	f := i18n.UseFormatter()
	tr := trFor(f)
	k := kitTextFor(f)
	day, setDay := tela.UseState(aria.Date{})
	return grid(
		demo(tr("picker.basicDemo", "Basic"), tr("picker.basicNote", "A button that shows the date and opens a calendar in a popover; choosing a date closes it and the focus goes back to the button."), col,
			kit.DatePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Value: &day, OnValueChange: setDay.Set, Class: "w-64", AriaLabel: tr("picker.date", "Date"), Placeholder: k.PickDate},
			readout(tr("picker.chosen", "Chosen: {date}", "date", long(f, tr, day)))),
		demo(tr("picker.inAFieldDemo", "In a Field"), tr("picker.inAFieldNote", "The field's label names the button and its description describes it."), col,
			kit.Field{Class: "max-w-xs", Label: tr("picker.birth", "Date of birth"), Description: tr("picker.birthHint", "Your age is calculated from it."),
				Children: kit.DatePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Class: "w-full", Placeholder: tr("picker.birthday", "Select your birthday"), Max: today}}),
		demo(tr("picker.appointmentDemo", "Appointment"), tr("picker.appointmentNote", "Min and IsDateUnavailable: a booking window without weekends."), "",
			kit.DatePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Class: "w-64", Placeholder: tr("picker.chooseDay", "Choose a day"), Min: today, Max: today.AddDays(60), IsDateUnavailable: weekend, AriaLabel: tr("picker.appointment", "Appointment")}),
		demo(tr("picker.formatDemo", "Format"), tr("picker.formatNote", "Format writes the date on the button, here in the medium style of the formatter."), "",
			kit.DatePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Class: "w-64", AriaLabel: tr("picker.deadline", "Deadline"), DefaultValue: aria.Date{Year: 2026, Month: time.December, Day: 1},
				Format: func(f i18n.Formatter, d aria.Date) string { return f.Date(d.Time(nil), i18n.Medium) }}),
		demo(tr("picker.statesDemo", "States"), tr("picker.statesNote", "Disabled and invalid."), "",
			kit.DatePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Disabled: true, Class: "w-56", AriaLabel: tr("picker.disabled", "Disabled"), Placeholder: k.PickDate},
			kit.DatePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Invalid: true, Class: "w-56", AriaLabel: tr("picker.invalid", "Invalid"), Placeholder: tr("picker.required", "Required")}),
	)
}

func dateRangePickerPage() tela.Node {
	f := i18n.UseFormatter()
	tr := trFor(f)
	k := kitTextFor(f)
	trip, setTrip := tela.UseState(aria.DateRange{})
	return grid(
		demo(tr("rangePicker.basicDemo", "Basic"), tr("rangePicker.basicNote", "The button shows both ends; the popover holds two months and closes when the range is completed."), col,
			kit.DateRangePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Value: &trip, OnValueChange: setTrip.Set, Class: "w-72", AriaLabel: tr("rangePicker.trip", "Trip"), Placeholder: k.PickDateRange},
			readout(rangeText(f, tr, trip))),
		demo(tr("rangePicker.withAValueDemo", "With a value"), tr("rangePicker.withAValueNote", "DefaultValue starts the picker on a range."), "",
			kit.DateRangePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Class: "w-72", AriaLabel: tr("rangePicker.sprint", "Sprint"),
				DefaultValue: aria.DateRange{Start: aria.Date{Year: 2026, Month: time.October, Day: 20}, End: aria.Date{Year: 2026, Month: time.November, Day: 5}}}),
		demo(tr("rangePicker.inAFieldDemo", "In a Field"), "", col,
			kit.Field{Class: "max-w-xs", Label: tr("rangePicker.tripDates", "Trip dates"), Description: tr("rangePicker.tripHint", "Choose when you leave and when you come back."),
				Children: kit.DateRangePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Class: "w-full", Min: today, Placeholder: tr("rangePicker.pick", "Pick your dates")}}),
		demo(tr("rangePicker.disabledDemo", "Disabled"), "", "",
			kit.DateRangePicker{PreviousLabel: k.Previous, NextLabel: k.Next, NarrowWeekdays: k.Narrow, Today: today, Disabled: true, Class: "w-72", AriaLabel: tr("rangePicker.disabled", "Disabled"), Placeholder: k.PickDateRange}),
	)
}
