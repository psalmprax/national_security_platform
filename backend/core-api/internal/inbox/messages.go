package inbox

import (
	"fmt"
	"os"
	"strings"
)

// catalog holds message texts by language. A country pack adds languages;
// English is the fallback for any key a language lacks.
var catalog = map[string]map[string]string{
	"en": {
		"assignment.title":          "New assignment",
		"assignment.body":           "Mission %s to incident %s (%s).",
		"assignment.eta":            " Estimated %d min.",
		"assignment_update.title":   "Mission %s: %s",
		"assignment_update.body":    "Mission %s to incident %s is now %s.",
		"report.title":              "Update on your report %s",
		"report.HELP_DISPATCHED":    "Help has been dispatched to your report.",
		"report.RESPONDERS_ON_SITE": "Responders have reached the location of your report.",
		"report.RESOLVED":           "Responders have closed the incident you reported.",
		"report.VERIFIED":           "Your report has been confirmed by an officer.",
		"incident.title":            "New %s incident",
		"incident.body":             "Incident %s (%s, %s) for your agency.",
		"sensor.offline.title":      "Sensor offline: %s",
		"sensor.offline.body":       "Sensor %s has stopped reporting.",
		"sensor.silent.title":       "Sensor silent: %s",
		"sensor.silent.body":        "Sensor %s has sent nothing for 30 minutes.",
		"sensor.battery.title":      "Low battery: %s",
		"sensor.battery.body":       "The battery of sensor %s is at %d%%.",
		"push.title":                "New message",
		"push.body":                 "Open the app to read it.",
	},
	"fr": {
		"assignment.title":          "Nouvelle mission",
		"assignment.body":           "Mission %s vers l'incident %s (%s).",
		"assignment.eta":            " Arrivée estimée dans %d min.",
		"assignment_update.title":   "Mission %s : %s",
		"assignment_update.body":    "La mission %s vers l'incident %s est maintenant %s.",
		"report.title":              "Point sur votre signalement %s",
		"report.HELP_DISPATCHED":    "Des secours ont été envoyés suite à votre signalement.",
		"report.RESPONDERS_ON_SITE": "Les secours sont arrivés sur le lieu de votre signalement.",
		"report.RESOLVED":           "Les secours ont clôturé l'incident que vous avez signalé.",
		"report.VERIFIED":           "Votre signalement a été confirmé par un agent.",
		"incident.title":            "Nouvel incident : %s",
		"incident.body":             "Incident %s (%s, %s) pour votre agence.",
		"sensor.offline.title":      "Capteur hors ligne : %s",
		"sensor.offline.body":       "Le capteur %s ne transmet plus.",
		"sensor.silent.title":       "Capteur silencieux : %s",
		"sensor.silent.body":        "Le capteur %s n'a rien envoyé depuis 30 minutes.",
		"sensor.battery.title":      "Batterie faible : %s",
		"sensor.battery.body":       "La batterie du capteur %s est à %d %%.",
		"push.title":                "Nouveau message",
		"push.body":                 "Ouvrez l'application pour le lire.",
	},
}

// Languages lists the languages messages can be sent in.
func Languages() []string {
	out := make([]string, 0, len(catalog))
	for k := range catalog {
		out = append(out, k)
	}
	return out
}

// SupportedLanguage reports whether lang has a catalogue.
func SupportedLanguage(lang string) bool {
	_, ok := catalog[normalizeLang(lang)]
	return ok
}

func normalizeLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	return lang
}

// defaultLanguage is the deployment's language for users who chose none
// (NSP_DEFAULT_LANGUAGE, part of the country pack), else English.
func defaultLanguage() string {
	if l := normalizeLang(os.Getenv("NSP_DEFAULT_LANGUAGE")); SupportedLanguage(l) {
		return l
	}
	return "en"
}

// T renders key in lang, falling back to English.
func T(lang, key string, args ...any) string {
	f, ok := catalog[normalizeLang(lang)][key]
	if !ok {
		f = catalog["en"][key]
	}
	if len(args) == 0 {
		return f
	}
	return fmt.Sprintf(f, args...)
}
