// Package i18n provides the UI translations (German and English).
// The active language is a global setting ("de" or "en", default "de").
package i18n

import "strings"

// T returns the translation for key in the given language.
// Unknown languages fall back to German; unknown keys return the key itself.
func T(lang, key string) string {
	m := messages[Normalize(lang)]
	if m == nil {
		m = messages["de"]
	}
	if s, ok := m[key]; ok {
		return s
	}
	if s, ok := messages["de"][key]; ok {
		return s
	}
	return key
}

// Normalize maps any input to a supported language code ("de" or "en").
// Groß-/Kleinschreibung und Leerzeichen werden ignoriert.
func Normalize(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "en":
		return "en"
	default:
		return "de"
	}
}

var messages = map[string]map[string]string{
	"de": {
		// Layout
		"nav.global":   "Global",
		"theme.toggle": "Theme",
		// Dashboard
		"dash.title":        "Projekte",
		"dash.newProject":   "Neues Projekt",
		"dash.sort":         "Sortierung",
		"sort.created":      "Neueste zuerst",
		"sort.name":         "Name (A–Z)",
		"sort.activity":     "Letzte Aktivität",
		"dash.archivedMode": "Projekt-Status",
		"dash.modeActive":   "Laufende Projekte",
		"dash.modeArchived": "Archivierte Projekte",
		"dash.modeAll":      "Alle Projekte",
		"dash.noProjects":   "Noch keine Projekte. Lege eines an!",
		"dash.tasks":        "Tasks",
		"dash.open":         "offen",
		"dash.overdue":      "überfällig",
		"dash.progress":     "Fortschritt",
		// Project dialog
		"dialog.projectTitle":    "Neues Projekt",
		"dialog.name":            "Name",
		"dialog.description":     "Beschreibung",
		"dialog.cancel":          "Abbrechen",
		"dialog.importFile":      "Markdown-Datei importieren (optional)",
		"dialog.importOverwrite": "Bestehende Daten überschreiben",
		"dialog.importNew":       "Neues Projekt anlegen",
		"dialog.importMode":      "Bei vorhandenem Projekt",
		"dialog.needNameOrFile":  "Bitte Projektname angeben oder eine Markdown-Datei importieren.",
		"settings.export":        "Export (Markdown)",
		"dialog.create":          "Anlegen",
		// Board
		"board.changeStatus": "Status wechseln",
		"filter.owner":       "Agent",
		"filter.ownerNone":   "ohne",
		"filter.label":       "Label",
		"filter.module":      "Modul",
		"filter.priority":    "Priorität",
		"filter.status":      "Status",
		"filter.text":        "Text",
		"filter.open":        "offen",
		"filter.done":        "erledigt",
		"filter.reset":       "Zurücksetzen",
		"board.addTask":      "Task",
		"board.settings":     "Einstellungen",
		// Task modal
		"modal.new":           "Neuer Task",
		"modal.edit":          "Task bearbeiten",
		"modal.description":   "Beschreibung",
		"modal.chars":         "Zeichen",
		"modal.owner":         "Agent",
		"modal.lane":          "Lane (Status)",
		"modal.label":         "Label",
		"modal.module":        "Modul",
		"modal.priority":      "Priorität",
		"modal.due":           "Fällig am",
		"modal.result":        "Resultat",
		"modal.delete":        "Löschen",
		"modal.cancel":        "Abbrechen",
		"modal.save":          "Speichern",
		"modal.deleteConfirm": "Task wirklich löschen?",
		// Settings (project + global)
		"settings.title":              "Einstellungen",
		"settings.back":               "Zurück zum Board",
		"settings.project":            "Projekt",
		"settings.labels":             "Labels",
		"settings.modules":            "Module",
		"settings.priorities":         "Prioritäten",
		"settings.add":                "Hinzufügen",
		"settings.remove":             "Entfernen",
		"settings.noOwners":           "Noch keine Agenten.",
		"settings.newOwner":           "Neuer Agentenname",
		"settings.newLabel":           "Neues Label",
		"settings.newModule":          "Neues Modul",
		"settings.newPriority":        "Neue Priorität",
		"settings.defaults":           "Defaults für neue Projekte",
		"settings.projectDefaults":    "Einstellungen dieses Projekts",
		"settings.projectAgentsDesc":  "Agents, die diesem Projekt zugewiesen sind. Jeder Agent bekommt eine eigene MCP-URL mit ?agent=<name>.",
		"settings.agentNames":         "Agent-Namen",
		"settings.agentNamesDesc":     "Globale Agent-Liste. Jeder Agent bekommt eine eigene MCP-URL mit ?agent=<name> — die Session wird an den Namen gebunden. Kopieren und im Agent-Profil als MCP-Endpoint hinterlegen.",
		"settings.copyURL":            "MCP-URL kopieren",
		"settings.deleteOwnerTitle":   "Agent entfernen",
		"settings.reassignTo":         "Offene Tasks übertragen an",
		"settings.deleteOwnerConfirm": "Entfernen & übertragen",
		"settings.agents":             "Agents",
		"filter.due":                  "Fälligkeit",
		"filter.dueToday":             "Heute",
		"filter.dueTomorrow":          "Morgen",
		"filter.dueDayAfter":          "Übermorgen",
		"filter.dueWeek":              "Diese Woche",
		"filter.dueMonth":             "Dieser Monat",
		"filter.dueOverdue":           "Überfällig",
		"filter.clear":                "Suche löschen",
		"board.laneFocus":             "Lane auf volle Breite",
		"settings.language":           "Sprache",
		"settings.up":                 "Nach oben",
		"settings.deleteProject":      "Projekt löschen",
		"settings.danger":             "Gefahrenzone",
		"settings.dangerHint":         "Löscht das Projekt mit allen Lanes, Labels, Modulen, Prioritäten und Tasks.",
		"settings.deleteConfirm":      "Tippe zur Bestätigung den Namen ein",
		"settings.archive":            "Archivieren",
		"settings.restore":            "Wiederherstellen",
	},
	"en": {
		// Layout
		"nav.global":   "Global",
		"theme.toggle": "Theme",
		// Dashboard
		"dash.title":        "Projects",
		"dash.newProject":   "New Project",
		"dash.sort":         "Sort",
		"sort.created":      "Newest first",
		"sort.name":         "Name (A–Z)",
		"sort.activity":     "Last activity",
		"dash.archivedMode": "Project status",
		"dash.modeActive":   "Active projects",
		"dash.modeArchived": "Archived projects",
		"dash.modeAll":      "All projects",
		"dash.noProjects":   "No projects yet. Create one!",
		"dash.tasks":        "tasks",
		"dash.open":         "open",
		"dash.overdue":      "overdue",
		"dash.progress":     "progress",
		// Project dialog
		"dialog.projectTitle":    "New Project",
		"dialog.name":            "Name",
		"dialog.description":     "Description",
		"dialog.cancel":          "Cancel",
		"dialog.create":          "Create",
		"dialog.importFile":      "Import Markdown file (optional)",
		"dialog.importOverwrite": "Overwrite existing data",
		"dialog.importNew":       "Create new project",
		"dialog.importMode":      "If project already exists",
		"dialog.needNameOrFile":  "Please enter a project name or import a Markdown file.",
		"settings.export":        "Export (Markdown)",
		// Board
		"board.changeStatus": "Change status",
		"filter.owner":       "Agent",
		"filter.ownerNone":   "none",
		"filter.label":       "Label",
		"filter.module":      "Module",
		"filter.priority":    "Priority",
		"filter.status":      "Status",
		"filter.text":        "Text",
		"filter.open":        "open",
		"filter.done":        "done",
		"filter.reset":       "Reset",
		"board.addTask":      "Task",
		"board.settings":     "Settings",
		// Task modal
		"modal.new":           "New Task",
		"modal.edit":          "Edit Task",
		"modal.description":   "Description",
		"modal.chars":         "chars",
		"modal.owner":         "Agent",
		"modal.lane":          "Lane (Status)",
		"modal.label":         "Label",
		"modal.module":        "Module",
		"modal.priority":      "Priority",
		"modal.due":           "Due date",
		"modal.result":        "Result",
		"modal.delete":        "Delete",
		"modal.cancel":        "Cancel",
		"modal.save":          "Save",
		"modal.deleteConfirm": "Really delete this task?",
		// Settings (project + global)
		"settings.title":              "Settings",
		"settings.back":               "Back to board",
		"settings.project":            "Project",
		"settings.labels":             "Labels",
		"settings.modules":            "Modules",
		"settings.priorities":         "Priorities",
		"settings.add":                "Add",
		"settings.remove":             "Remove",
		"settings.noOwners":           "No agents yet.",
		"settings.newOwner":           "New agent name",
		"settings.newLabel":           "New label",
		"settings.newModule":          "New module",
		"settings.newPriority":        "New priority",
		"settings.defaults":           "Defaults for new projects",
		"settings.projectDefaults":    "Settings for this project",
		"settings.projectAgentsDesc":  "Agents assigned to this project. Each agent gets its own MCP URL with ?agent=<name>.",
		"settings.agentNames":         "Agent names",
		"settings.agentNamesDesc":     "Global agent list. Each agent gets its own MCP URL with ?agent=<name> — the session binds to that name. Copy it into the agent profile as MCP endpoint.",
		"settings.copyURL":            "Copy MCP URL",
		"settings.deleteOwnerTitle":   "Remove agent",
		"settings.reassignTo":         "Transfer open tasks to",
		"settings.deleteOwnerConfirm": "Remove & transfer",
		"settings.agents":             "Agents",
		"filter.due":                  "Due",
		"filter.dueToday":             "Today",
		"filter.dueTomorrow":          "Tomorrow",
		"filter.dueDayAfter":          "Day after",
		"filter.dueWeek":              "This week",
		"filter.dueMonth":             "This month",
		"filter.dueOverdue":           "Overdue",
		"filter.clear":                "Clear search",
		"board.laneFocus":             "Lane to full width",
		"settings.language":           "Language",
		"settings.up":                 "Move up",
		"settings.deleteProject":      "Delete project",
		"settings.danger":             "Danger zone",
		"settings.dangerHint":         "Deletes the project with all lanes, labels, modules, priorities and tasks.",
		"settings.deleteConfirm":      "Type the name to confirm",
		"settings.archive":            "Archive",
		"settings.restore":            "Restore",
	},
}
