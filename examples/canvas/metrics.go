package main

import (
	"fmt"
	"strings"
)

// metric is one series of the chart: twelve months of something.
type metric struct {
	Key, Label string
	Values     []float64
	// Format writes a value as the axis, the tooltip and the text do.
	Format func(float64) string
}

var months = []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

func thousands(prefix string) func(float64) string {
	return func(v float64) string { return fmt.Sprintf("%s%.1fk", prefix, v) }
}

func whole(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	if len(s) > 3 {
		s = s[:len(s)-3] + "," + s[len(s)-3:]
	}
	return s
}

// The data of the demonstration.
var metrics = []metric{
	{"visitors", "Visitors", []float64{8.2, 9.1, 8.7, 10.4, 11.9, 11.2, 13.6, 15.1, 14.4, 16.8, 18.2, 17.4}, thousands("")},
	{"signups", "Sign-ups", []float64{420, 465, 510, 480, 590, 705, 668, 790, 862, 840, 975, 1120}, whole},
	{"revenue", "Revenue", []float64{31.2, 28.4, 33.9, 36.5, 35.1, 41.8, 44.6, 43.2, 49.9, 53.4, 51.7, 58.3}, thousands("$")},
}

func metricOf(key string) metric {
	for _, m := range metrics {
		if m.Key == key {
			return m
		}
	}
	return metrics[0]
}

// byMonth says the value of every month.
func (m metric) byMonth() string {
	all := make([]string, len(m.Values))
	for i, v := range m.Values {
		all[i] = months[i] + " " + m.Format(v)
	}
	return m.Label + " by month: " + strings.Join(all, ", ") + "."
}
