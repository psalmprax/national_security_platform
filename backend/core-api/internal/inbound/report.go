// Package inbound takes reports by SMS and USSD, for people without the
// app or a data connection: a keyword text ("FIRE Makola market smoke"), or
// a USSD menu (*384*123#) that asks what happened and where.
package inbound

import (
	"os"
	"strings"
	"unicode"
)

// Type is a kind of incident a person can report by SMS or USSD.
type Type struct {
	Code  string // alerts.alert_type
	Label map[string]string
}

// Types are offered on the USSD menu, in this order.
var Types = []Type{
	{"FIRE", map[string]string{"en": "Fire", "fr": "Incendie"}},
	{"MEDICAL", map[string]string{"en": "Medical emergency", "fr": "Urgence médicale"}},
	{"ATTACK", map[string]string{"en": "Attack or violence", "fr": "Attaque ou violence"}},
	{"ARMED_ROBBERY", map[string]string{"en": "Robbery", "fr": "Vol à main armée"}},
	{"KIDNAPPING", map[string]string{"en": "Kidnapping", "fr": "Enlèvement"}},
	{"ROAD_CRASH", map[string]string{"en": "Road crash", "fr": "Accident de la route"}},
	{"FLOOD", map[string]string{"en": "Flood", "fr": "Inondation"}},
	{"OTHER", map[string]string{"en": "Something else", "fr": "Autre"}},
}

// keywords start an SMS report, in English and French and a few widely
// used words in Hausa, Swahili and Pidgin. Anything else is reported as
// OTHER with the whole text.
var keywords = map[string]string{
	"SOS": "SOS", "HELP": "SOS", "AIDE": "SOS", "AU SECOURS": "SOS", "SECOURS": "SOS", "TAIMAKO": "SOS", "MSAADA": "SOS",
	"FIRE": "FIRE", "FEU": "FIRE", "INCENDIE": "FIRE", "WUTA": "FIRE",
	"MEDICAL": "MEDICAL", "AMBULANCE": "MEDICAL", "MEDICAL EMERGENCY": "MEDICAL", "MALADE": "MEDICAL", "BLESSE": "MEDICAL",
	"ATTACK": "ATTACK", "ATTAQUE": "ATTACK", "VIOLENCE": "ATTACK", "SHOOTING": "ATTACK", "GUNSHOT": "ATTACK", "FUSILLADE": "ATTACK", "HARI": "ATTACK",
	"ROBBERY": "ARMED_ROBBERY", "ROBBER": "ARMED_ROBBERY", "ROBBERS": "ARMED_ROBBERY", "BRAQUAGE": "ARMED_ROBBERY", "VOL": "ARMED_ROBBERY", "THIEF": "ARMED_ROBBERY", "THIEVES": "ARMED_ROBBERY", "FASHI": "ARMED_ROBBERY",
	"KIDNAP": "KIDNAPPING", "KIDNAPPING": "KIDNAPPING", "ENLEVEMENT": "KIDNAPPING", "RAPT": "KIDNAPPING", "SACE": "KIDNAPPING",
	"ACCIDENT": "ROAD_CRASH", "CRASH": "ROAD_CRASH", "HATSARI": "ROAD_CRASH", "AJALI": "ROAD_CRASH",
	"FLOOD": "FLOOD", "INONDATION": "FLOOD", "AMBALIYA": "FLOOD", "MAFURIKO": "FLOOD",
	"REPORT": "", "ALERT": "", "ALERTE": "", "NSP": "",
}

// Report is what a person said by SMS.
type Report struct {
	Type   string // alert type; SOS for a call for help
	Detail string // the rest of the message
}

// ParseSMS reads "KEYWORD rest of message". A leading REPORT/ALERT word is
// skipped, so "REPORT FIRE …" works too. Unknown first words make the
// whole message an OTHER report.
func ParseSMS(text string) Report {
	text = strings.TrimSpace(text)
	words := strings.Fields(text)
	i := 0
	for i < len(words) {
		w := fold(words[i])
		// Two-word keywords first ("AU SECOURS", "MEDICAL EMERGENCY").
		if i+1 < len(words) {
			if t, ok := keywords[w+" "+fold(words[i+1])]; ok && t != "" {
				return Report{Type: t, Detail: strings.Join(words[i+2:], " ")}
			}
		}
		t, ok := keywords[w]
		if !ok {
			break
		}
		if t != "" {
			return Report{Type: t, Detail: strings.Join(words[i+1:], " ")}
		}
		i++ // REPORT / ALERT: look at the next word
	}
	return Report{Type: "OTHER", Detail: strings.Join(words[i:], " ")}
}

// fold upper-cases a word and drops accents and punctuation, so "Feu!",
// "FEU" and "feu" match, and "Enlèvement" matches "ENLEVEMENT".
func fold(w string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(w) {
		switch r {
		case 'À', 'Â', 'Ä':
			r = 'A'
		case 'É', 'È', 'Ê', 'Ë':
			r = 'E'
		case 'Î', 'Ï':
			r = 'I'
		case 'Ô', 'Ö':
			r = 'O'
		case 'Ù', 'Û', 'Ü':
			r = 'U'
		case 'Ç':
			r = 'C'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Language is the deployment's language for replies (NSP_DEFAULT_LANGUAGE:
// en or fr; English otherwise).
func Language() string {
	if strings.HasPrefix(strings.ToLower(os.Getenv("NSP_DEFAULT_LANGUAGE")), "fr") {
		return "fr"
	}
	return "en"
}

func label(t Type, lang string) string {
	if l, ok := t.Label[lang]; ok {
		return l
	}
	return t.Label["en"]
}

var text = map[string]map[string]string{
	"en": {
		"received":  "Report received (ref %s). Responders have been told.",
		"sos":       "Help request received (ref %s). Responders have been told. Stay safe.",
		"place":     " Place: %s.",
		"noplace":   " Add the town or district next time so we can find you.",
		"emergency": " In danger now? Call %s.",
		"limited":   "Too many reports from this number. Please wait a few minutes.",
		"empty":     "Send the kind of incident, the place and what is happening, e.g. FIRE Makola market smoke.",
		"what":      "Report an emergency. What happened?",
		"where1":    "Where? Choose the %s:",
		"where2":    "Choose the %s:",
		"unknown":   "I don't know",
		"more":      "More",
		"back":      "Back",
		"confirm":   "Send this report?\n%s\n1 Send\n2 Cancel",
		"cancelled": "Report cancelled. Nothing was sent.",
		"invalid":   "That choice is not on the list. Dial again to start over.",
		"error":     "Sorry, the report could not be sent. Try again or call for help.",
	},
	"fr": {
		"received":  "Signalement reçu (réf %s). Les secours sont prévenus.",
		"sos":       "Appel à l'aide reçu (réf %s). Les secours sont prévenus. Restez en sécurité.",
		"place":     " Lieu : %s.",
		"noplace":   " Indiquez la ville ou le quartier la prochaine fois pour qu'on vous trouve.",
		"emergency": " En danger ? Appelez le %s.",
		"limited":   "Trop de signalements depuis ce numéro. Attendez quelques minutes.",
		"empty":     "Envoyez le type d'incident, le lieu et ce qui se passe, ex. FEU marché central fumée.",
		"what":      "Signaler une urgence. Que se passe-t-il ?",
		"where1":    "Où ? Choisissez : %s",
		"where2":    "Choisissez : %s",
		"unknown":   "Je ne sais pas",
		"more":      "Suite",
		"back":      "Retour",
		"confirm":   "Envoyer ce signalement ?\n%s\n1 Envoyer\n2 Annuler",
		"cancelled": "Signalement annulé. Rien n'a été envoyé.",
		"invalid":   "Ce choix n'est pas dans la liste. Recomposez pour recommencer.",
		"error":     "Désolé, le signalement n'a pas pu être envoyé. Réessayez ou appelez les secours.",
	},
}

func msg(lang, key string) string {
	if m, ok := text[lang][key]; ok {
		return m
	}
	return text["en"][key]
}
