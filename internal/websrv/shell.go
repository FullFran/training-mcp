package websrv

// The shell every page shares: its document head, its header with the way back,
// and the bottom bar. templates/shell.html draws it from pageShell, which is
// worked out here from the data each page is already rendered with, so no
// handler has to know about it.

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// The four sections of the bottom bar, as index.html's data-tab names them.
const (
	navHome     = "home"
	navPlan     = "plan"
	navProgress = "progress"
	navYou      = "you"
)

const (
	planStyles = "pages-plan.css"
	dataStyles = "pages-data.css"
)

// pageShell is what a full page tells the shared shell about itself.
type pageShell struct {
	// Title is the document title without the app's name, unique per page.
	Title string
	// Heading is the page's one h1, Chip the short note beside it.
	Heading, Chip string
	// Nav is the bottom bar's current section.
	Nav string
	// Back is the parent page's URL and BackLabel its name. Empty on the four
	// tabs, which have no parent.
	Back, BackLabel string
	// Main is the id of the page's main landmark, where the skip link lands.
	Main string
	// Styles are the page stylesheets linked after app.css.
	Styles []string
	// Pill is the way back to a running workout, nil when there is none.
	Pill *runningPill
}

// runningPill is today's workout as the pill above the bottom bar shows it.
type runningPill struct {
	Name, Count string
	SessionID   int64
	// Elapsed is the workout's age in seconds by the server's clock; Timed says
	// whether it is known.
	Timed   bool
	Elapsed int
}

// homeScreens names each screen of index.html, keyed by pageData.Mode: its
// title, its section of the bar and the id of its main landmark. modes.js
// keeps the same names while switching screens in place.
var homeScreens = map[string]pageShell{
	"home":     {Title: "Entrenar", Nav: navHome, Main: "home"},
	"train":    {Title: "Entreno en curso", Nav: navHome, Main: "train"},
	"plan":     {Title: "Planificar", Nav: navPlan, Main: "chat"},
	"progress": {Title: "Progreso", Nav: navProgress, Main: "progress"},
	"you":      {Title: "Tú", Nav: navYou, Main: "you"},
}

// shellFor describes the page a template renders. A template that answers with
// a fragment gets the zero value and draws no shell.
func (s *Server) shellFor(ctx context.Context, name string, data pageData) pageShell {
	if name == "index.html" {
		p, ok := homeScreens[data.Mode]
		if !ok {
			p = homeScreens["home"]
		}
		// The four tabs live in this one document.
		p.Styles = []string{planStyles, dataStyles}
		return p
	}

	var p pageShell
	// under places a page below one of the tabs, which is also its way back.
	under := func(nav, heading string) {
		p = pageShell{Title: heading, Heading: heading, Nav: nav, Main: "contenido"}
		switch nav {
		case navPlan:
			p.Back, p.BackLabel, p.Styles = s.base+"/?modo=planificar", "Planificar", []string{planStyles}
		case navProgress:
			p.Back, p.BackLabel, p.Styles = s.base+"/?modo=progreso", "Progreso", []string{dataStyles}
		default:
			p.Back, p.BackLabel, p.Styles = s.base+"/?modo=tu", "Tú", []string{dataStyles}
		}
	}

	switch name {
	case "plans.html":
		under(navPlan, "Rutinas")
		p.Main = "plans"
		if data.Creating {
			p.Title, p.Heading = "Nueva rutina", "Nueva rutina"
		} else if data.Editing != 0 {
			for _, plan := range data.Plans {
				if plan.ID == data.Editing {
					p.Title, p.Heading = "Editar "+plan.Name, "Editar rutina"
				}
			}
		}
	case "review.html":
		under(navPlan, "Revisar")
	case "memory.html":
		under(navPlan, "Memoria")
	case "blocks.html":
		under(navPlan, "Bloques")
		if shown := data.Periodization.Shown; data.Periodization.Single && shown != nil {
			// One block's page sits below the overview of all of them.
			p.Title, p.Heading = "Bloque "+shown.Intent+" ("+strconv.FormatInt(shown.ID, 10)+")", "Bloque"
			p.Back, p.BackLabel = s.base+"/blocks", "Bloques"
		}
	case "connectors.html":
		under(navPlan, "Conectores")
	case "session.html":
		date := shortDate(data.Session.Date)
		under(navProgress, "Sesión")
		p.Title, p.Chip = "Sesión del "+date, date
		if data.Session.Date == data.Today {
			p.Chip += " · hoy"
		}
		if data.EditSets {
			p.Title, p.Heading = "Editar series del "+date, "Editar series"
			p.Back, p.BackLabel = s.base+"/s/"+strconv.FormatInt(data.Session.ID, 10), "la sesión"
		}
	case "past.html":
		under(navProgress, "Añadir sesión pasada")
	case "measure.html":
		date := shortDate(data.Measure.Entry.Date)
		under(navProgress, "Medición")
		p.Title, p.Chip = "Medición del "+date, date
	case "exercise.html":
		under(navProgress, data.Exercise.Exercise)
		p.Chip = data.Exercise.MuscleGroup
	case "meals.html":
		under(navYou, "Comidas")
		p.Chip = shortDate(data.Meals.Date)
		if data.Meals.Date != data.Today {
			p.Title = "Comidas del " + p.Chip
		}
	case "meal.html":
		under(navYou, "Corregir comida")
		p.Chip = shortDate(data.Meal.Day)
		p.Title = "Corregir comida del " + p.Chip
		p.Back, p.BackLabel = s.base+"/meals?fecha="+url.QueryEscape(data.Meal.Day), "las comidas del día"
	case "catalogue.html":
		under(navYou, "Ejercicios")
	case "landmarks.html":
		under(navYou, "Límites de volumen")
	case "import.html":
		under(navYou, "Importar historial")
	case "lbfix.html":
		under(navYou, "Corregir pesos en lb")
	default:
		return pageShell{}
	}
	p.Pill = s.runningPill(ctx)
	return p
}

// runningPill reads today's workout. A page is still worth showing without its
// pill, so a failed read only leaves it out.
func (s *Server) runningPill(ctx context.Context) *runningPill {
	live, err := s.service(ctx).LiveWorkout(ctx)
	if err != nil || live.Session == nil {
		return nil
	}
	today := pageData{Session: *live.Session, Progress: live.Progress}
	if !today.Active() {
		return nil
	}
	pill := &runningPill{Name: today.Session.PlanName, SessionID: today.Session.ID, Count: strconv.Itoa(today.WorkingSetCount())}
	if pill.Name == "" {
		pill.Name = "Entreno libre"
	}
	if len(today.Progress) > 0 {
		pill.Count += "/" + strconv.Itoa(today.PlannedSets())
	}
	if at, err := time.Parse(time.RFC3339, live.Session.StartedAt); err == nil {
		pill.Timed, pill.Elapsed = true, max(0, int(s.clock().Sub(at)/time.Second))
	}
	return pill
}
