// Package i18n provides the UI translations (German and English).
// The active language is a global setting ("de" or "en", default "de").
package i18n

// T returns the translation for key in the given language.
// Unknown languages fall back to German; unknown keys return the key itself.
func T(lang, key string) string {
	m := messages[lang]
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
func Normalize(lang string) string {
	switch lang {
	case "en":
		return "en"
	default:
		return "de"
	}
}

var messages = map[string]map[string]string{
	"de": {
		// Layout
		"nav.global":       "Global",
		"theme.toggle":     "Theme",
		// Dashboard
		"dash.title":         "Projekte",
		"dash.newProject":    "Neues Projekt",
		"dash.sort":          "Sortierung",
		"sort.created":       "Neueste zuerst",
		"sort.name":          "Name (A–Z)",
		"sort.activity":      "Letzte Aktivität",
		"dash.showArchived":  "archivierte anzeigen",
		"dash.noProjects":    "Noch keine Projekte. Lege eines an!",
		"dash.tasks":         "Tasks",
		"dash.open":          "offen",
		"dash.overdue":       "überfällig",
		"dash.progress":      "Fortschritt",
		// Project dialog
		"dialog.projectTitle": "Neues Projekt",
		"dialog.name":         "Name",
		"dialog.description":  "Beschreibung",
		"dialog.cancel":       "Abbrechen",
		"dialog.create":       "Anlegen",
		// Board
		"filter.owner":      "Owner",
		"filter.label":      "Label",
		"filter.module":     "Modul",
		"filter.priority":   "Priorität",
		"filter.status":     "Status",
		"filter.text":       "Text",
		"filter.all":        "alle",
		"filter.open":       "offen",
		"filter.done":       "erledigt",
		"filter.overdueOnly": "nur überfällig",
		"filter.apply":      "Filtern",
		"filter.reset":      "Zurücksetzen",
		"board.addTask":     "Task",
		"board.settings":    "Einstellungen",
		"card.agentReport":  "gemeldet",
		"card.result":       "Resultat",
		// Task modal
		"modal.new":          "Neuer Task",
		"modal.edit":         "Task bearbeiten",
		"modal.description":  "Beschreibung",
		"modal.chars":        "Zeichen",
		"modal.owner":        "Owner",
		"modal.lane":         "Lane (Status)",
		"modal.label":        "Label",
		"modal.module":       "Modul",
		"modal.priority":     "Priorität",
		"modal.due":          "Fällig am",
		"modal.result":       "Resultat",
		"modal.agentReport":  "Gemeldet von",
		"modal.delete":       "Löschen",
		"modal.cancel":       "Abbrechen",
		"modal.save":         "Speichern",
		"modal.deleteConfirm": "Task wirklich löschen?",
		// Settings (project + global)
		"settings.title":        "Einstellungen",
		"settings.back":         "Zurück zum Board",
		"settings.project":      "Projekt",
		"settings.owners":       "Owner für dieses Projekt",
		"settings.lanes":        "Lanes",
		"settings.labels":       "Labels",
		"settings.modules":      "Module",
		"settings.priorities":   "Prioritäten",
		"settings.save":         "Speichern",
		"settings.add":          "Hinzufügen",
		"settings.remove":       "Entfernen",
		"settings.delete":       "Löschen",
		"settings.done":         "erledigt",
		"settings.noOwners":     "Noch keine Owner.",
		"settings.newOwner":     "Neuer Owner",
		"settings.newLane":      "Neue Lane",
		"settings.newLabel":     "Neues Label",
		"settings.newModule":    "Neues Modul",
		"settings.newPriority":  "Neue Priorität",
		"settings.defaults":     "Defaults für neue Projekte",
		"settings.globalOwners": "Owner (global)",
		"settings.globalTitle":  "Globale Einstellungen",
		"settings.language":     "Sprache",
		"settings.languageDe":   "Deutsch",
		"settings.languageEn":   "English",
		"settings.up":           "Nach oben",
		"settings.down":         "Nach unten",
		"settings.deleteProject": "Projekt löschen",
		"settings.danger":        "Gefahrenzone",
		"settings.dangerHint":    "Löscht das Projekt mit allen Lanes, Labels, Modulen, Prioritäten und Tasks.",
		"settings.deleteConfirm": "Tippe zur Bestätigung den Namen ein",
		"settings.archive":       "Archivieren",
		"settings.restore":       "Wiederherstellen",
		"settings.fixedLane":     "Fixe Lane (Workflow-Status), nicht löschbar",
		"settings.lanesFixed":    "Fix: Backlog + Offen → In Bearbeitung → Review → Abgeschlossen. Keine eigenen Lanes.",
	},
	"en": {
		// Layout
		"nav.global":       "Global",
		"theme.toggle":     "Theme",
		// Dashboard
		"dash.title":         "Projects",
		"dash.newProject":    "New Project",
		"dash.sort":          "Sort",
		"sort.created":       "Newest first",
		"sort.name":          "Name (A–Z)",
		"sort.activity":      "Last activity",
		"dash.showArchived":  "show archived",
		"dash.noProjects":    "No projects yet. Create one!",
		"dash.tasks":         "tasks",
		"dash.open":          "open",
		"dash.overdue":       "overdue",
		"dash.progress":      "progress",
		// Project dialog
		"dialog.projectTitle": "New Project",
		"dialog.name":         "Name",
		"dialog.description":  "Description",
		"dialog.cancel":       "Cancel",
		"dialog.create":       "Create",
		// Board
		"filter.owner":      "Owner",
		"filter.label":      "Label",
		"filter.module":     "Module",
		"filter.priority":   "Priority",
		"filter.status":     "Status",
		"filter.text":       "Text",
		"filter.all":        "all",
		"filter.open":       "open",
		"filter.done":       "done",
		"filter.overdueOnly": "only overdue",
		"filter.apply":      "Filter",
		"filter.reset":      "Reset",
		"board.addTask":     "Task",
		"board.settings":    "Settings",
		"card.agentReport":  "reported",
		"card.result":       "Result",
		// Task modal
		"modal.new":          "New Task",
		"modal.edit":         "Edit Task",
		"modal.description":  "Description",
		"modal.chars":        "chars",
		"modal.owner":        "Owner",
		"modal.lane":         "Lane (Status)",
		"modal.label":        "Label",
		"modal.module":       "Module",
		"modal.priority":     "Priority",
		"modal.due":          "Due date",
		"modal.result":       "Result",
		"modal.agentReport":  "Reported by",
		"modal.delete":       "Delete",
		"modal.cancel":       "Cancel",
		"modal.save":         "Save",
		"modal.deleteConfirm": "Really delete this task?",
		// Settings (project + global)
		"settings.title":        "Settings",
		"settings.back":         "Back to board",
		"settings.project":      "Project",
		"settings.owners":       "Owners for this project",
		"settings.lanes":        "Lanes",
		"settings.labels":       "Labels",
		"settings.modules":      "Modules",
		"settings.priorities":   "Priorities",
		"settings.save":         "Save",
		"settings.add":          "Add",
		"settings.remove":       "Remove",
		"settings.delete":       "Delete",
		"settings.done":         "done",
		"settings.noOwners":     "No owners yet.",
		"settings.newOwner":     "New owner",
		"settings.newLane":      "New lane",
		"settings.newLabel":     "New label",
		"settings.newModule":    "New module",
		"settings.newPriority":  "New priority",
		"settings.defaults":     "Defaults for new projects",
		"settings.globalOwners": "Owners (global)",
		"settings.globalTitle":  "Global Settings",
		"settings.language":     "Language",
		"settings.languageDe":   "Deutsch",
		"settings.languageEn":   "English",
		"settings.up":           "Move up",
		"settings.down":         "Move down",
		"settings.deleteProject": "Delete project",
		"settings.danger":        "Danger zone",
		"settings.dangerHint":    "Deletes the project with all lanes, labels, modules, priorities and tasks.",
		"settings.deleteConfirm": "Type the name to confirm",
		"settings.archive":       "Archive",
		"settings.restore":       "Restore",
		"settings.fixedLane":     "Fixed lane (workflow status), cannot be deleted",
		"settings.lanesFixed":    "Fixed: Backlog + Offen → In Bearbeitung → Review → Abgeschlossen. No custom lanes.",
	},
}