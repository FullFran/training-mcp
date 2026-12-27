package websrv

// Display values for the pages below Progreso and Tú. Nothing here changes
// what is stored or how a form is read.

import (
	"strconv"
	"time"
)

// longDate writes a date with its year, "3 ago 2026", for the lists that span
// years.
func longDate(date string) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return strconv.Itoa(d.Day()) + " " + months[d.Month()-1] + " " + strconv.Itoa(d.Year())
}

// sessionHeading names a session's page by its routine and day, "Torso A · dom
// 27 dic", in place of the shell's generic heading.
func sessionHeading(data pageData, page pageShell) pageShell {
	name := data.Session.PlanName
	if name == "" {
		name = "Entreno libre"
	}
	full := name + " · " + shortDate(data.Session.Date)
	// The heading says the date, so the chip only marks today's session.
	page.Chip = ""
	if data.Session.Date == data.Today {
		page.Chip = "hoy"
	}
	if data.EditSets {
		// The heading does not say the date here, so the chip does.
		if page.Chip == "" {
			page.Chip = shortDate(data.Session.Date)
		}
		page.Title = "Editar series · " + full
		return page
	}
	page.Title, page.Heading = full, full
	return page
}
