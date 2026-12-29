package engage

import (
	"fmt"
	"strings"

	"travelbuddy/api/internal/notification"
)

// mealText is one slot's wording in one language. %[1]s is the user's
// first name, %[2]s the place.
type mealText struct {
	title, place, generic string
}

var mealTexts = map[string]map[string]mealText{
	"breakfast": {
		"en": {"☕ Good morning, %[1]s", "Start the day at %[2]s, before the crowds. A local buddy can take you there.", "Fresh morning, open roads. Plan a breakfast trip with a local buddy."},
		"hi": {"☕ सुप्रभात, %[1]s", "दिन की शुरुआत %[2]s से करें, भीड़ से पहले। एक लोकल बडी आपको ले जा सकता है।", "ताज़ी सुबह, खुली सड़कें। लोकल बडी के साथ नाश्ते की सैर प्लान करें।"},
		"te": {"☕ శుభోదయం, %[1]s", "రద్దీకి ముందే %[2]s తో రోజు మొదలుపెట్టండి. లోకల్ బడ్డీ మిమ్మల్ని తీసుకెళ్తారు.", "తాజా ఉదయం. లోకల్ బడ్డీతో అల్పాహార యాత్ర ప్లాన్ చేయండి."},
	},
	"lunch": {
		"en": {"🍛 Lunch break, %[1]s?", "Pair lunch with a quick trip to %[2]s. Buddies nearby are free this afternoon.", "Find a local favourite for lunch and a short trip after. Buddies nearby are free."},
		"hi": {"🍛 लंच ब्रेक, %[1]s?", "लंच के साथ %[2]s की छोटी सैर करें। आस-पास के बडी आज दोपहर खाली हैं।", "लंच के लिए लोकल पसंदीदा जगह और उसके बाद छोटी सैर। आस-पास बडी खाली हैं।"},
		"te": {"🍛 లంచ్ బ్రేక్, %[1]s?", "లంచ్ తర్వాత %[2]s కి చిన్న ట్రిప్ వెళ్ళండి. దగ్గర్లోని బడ్డీలు ఈ మధ్యాహ్నం ఖాళీగా ఉన్నారు.", "లంచ్ కి లోకల్ ఫేవరెట్ ప్లేస్, తర్వాత చిన్న ట్రిప్. దగ్గర్లో బడ్డీలు ఖాళీగా ఉన్నారు."},
	},
	"snacks": {
		"en": {"🌅 Snack-time escape, %[1]s", "Golden hour at %[2]s starts soon. Grab a snack and go.", "Golden hour starts soon. Grab a snack and catch the sunset with a buddy."},
		"hi": {"🌅 स्नैक्स टाइम, %[1]s", "%[2]s पर गोल्डन आवर जल्द शुरू होगा। स्नैक लें और निकलें।", "गोल्डन आवर जल्द शुरू होगा। स्नैक लें और बडी के साथ सूर्यास्त देखें।"},
		"te": {"🌅 స్నాక్స్ టైమ్, %[1]s", "%[2]s వద్ద గోల్డెన్ అవర్ త్వరలో మొదలవుతుంది. స్నాక్ తీసుకుని బయలుదేరండి.", "గోల్డెన్ అవర్ త్వరలో. బడ్డీతో సూర్యాస్తమయం చూడండి."},
	},
	"dinner": {
		"en": {"🌙 Plans for tonight, %[1]s?", "Dinner near %[2]s? See what's on and book a buddy for tomorrow.", "Dinner by the sea tonight? See what's on and plan tomorrow with a buddy."},
		"hi": {"🌙 आज रात का प्लान, %[1]s?", "%[2]s के पास डिनर? देखें क्या चल रहा है और कल के लिए बडी बुक करें।", "आज रात समुद्र किनारे डिनर? देखें क्या चल रहा है और कल का प्लान बनाएं।"},
		"te": {"🌙 ఈ రాత్రి ప్లాన్, %[1]s?", "%[2]s దగ్గర డిన్నర్? ఏముందో చూసి రేపటికి బడ్డీని బుక్ చేయండి.", "ఈ రాత్రి సముద్రం ఒడ్డున డిన్నర్? రేపటికి బడ్డీతో ప్లాన్ చేయండి."},
	},
}

var buttonText = map[string]map[string]string{
	"view":    {"en": "View offer", "hi": "ऑफ़र देखें", "te": "ఆఫర్ చూడండి"},
	"later":   {"en": "Remind me later", "hi": "बाद में याद दिलाएं", "te": "తర్వాత గుర్తు చేయండి"},
	"explore": {"en": "Explore", "hi": "देखें", "te": "చూడండి"},
	"buddies": {"en": "Find a buddy", "hi": "बडी खोजें", "te": "బడ్డీని వెతకండి"},
	"code":    {"en": "Use code %s.", "hi": "कोड %s लगाएं।", "te": "కోడ్ %s వాడండి."},
}

func lang(locale string) string {
	if locale == "hi" || locale == "te" {
		return locale
	}
	return "en"
}

func button(id, locale string) string { return buttonText[id][lang(locale)] }

// composeMeal writes one user's meal-time idea: a live offer if there is
// one, else a place on their wishlist, else a featured destination. It
// reports false when there is nothing worth sending.
func composeMeal(slot string, u mealUser, offers []Offer, picks []Pick, day string) (notification.PushMessage, *string, bool) {
	l := lang(u.Locale)
	t, ok := mealTexts[slot][l]
	if !ok {
		return notification.PushMessage{}, nil, false
	}
	name := firstName(u.Name)
	later := notification.PushAction{ID: "later", Title: button("later", l)}
	data := map[string]string{"slot": slot}

	if len(offers) > 0 {
		o := offers[spread(u.ID, day, len(offers))]
		title := o.Title
		if o.Discount != "" {
			title = o.Discount + " · " + o.Title
		}
		body := o.Body
		if o.Code != "" {
			body += " " + fmt.Sprintf(buttonText["code"][l], o.Code)
		}
		data["offerId"] = o.ID
		if o.Code != "" {
			data["code"] = o.Code // the app shows it with a copy button
		}
		if o.Discount != "" {
			data["discount"] = o.Discount
		}
		data["offerTitle"], data["offerBody"] = o.Title, o.Body
		id := o.ID
		return notification.PushMessage{
			Title: emoji(t.title) + " " + title, Body: body, Image: o.Image, Link: o.Link, Channel: "offers", Data: data,
			Actions: []notification.PushAction{{ID: "view", Title: button("view", l), Link: o.Link}, later},
		}, &id, true
	}
	var p *Pick
	if u.Wish != nil {
		p = u.Wish
	} else if len(picks) > 0 {
		p = &picks[spread(u.ID, day, len(picks))]
	}
	if p == nil {
		return notification.PushMessage{
			Title: fmt.Sprintf(t.title, name), Body: t.generic, Link: "tb://explore", Channel: "offers", Data: data,
			Actions: []notification.PushAction{{ID: "buddies", Title: button("buddies", l), Link: "tb://buddies"}, later},
		}, nil, true
	}
	return notification.PushMessage{
		Title: fmt.Sprintf(t.title, name), Body: fmt.Sprintf(t.place, name, p.Name), Image: p.Image, Link: p.Link,
		Channel: "offers", Data: data,
		Actions: []notification.PushAction{
			{ID: "explore", Title: button("explore", l), Link: p.Link},
			{ID: "buddies", Title: button("buddies", l), Link: "tb://buddies"},
		},
	}, nil, true
}

// emoji is the leading emoji of a slot title.
func emoji(title string) string {
	if i := strings.IndexByte(title, ' '); i > 0 {
		return title[:i]
	}
	return ""
}

var reminderTexts = map[string]map[string][2]string{
	"trip24": {
		"en": {"Your trip is tomorrow", "You're meeting %s at %s tomorrow. Check the plan and say hello."},
		"hi": {"आपकी ट्रिप कल है", "आप कल %[2]s बजे %[1]s से मिल रहे हैं। प्लान देखें और नमस्ते कहें।"},
		"te": {"మీ ట్రిప్ రేపు", "రేపు %[2]s కి %[1]s ని కలుస్తున్నారు. ప్లాన్ చూసి హలో చెప్పండి."},
	},
	"trip1h": {
		"en": {"Starting in an hour", "%s meets you at %s. Share your live location when you head out."},
		"hi": {"एक घंटे में शुरू", "%[1]s आपसे %[2]s बजे मिलेंगे। निकलते समय अपनी लाइव लोकेशन शेयर करें।"},
		"te": {"ఒక గంటలో మొదలు", "%[1]s మిమ్మల్ని %[2]s కి కలుస్తారు. బయలుదేరేటప్పుడు లైవ్ లొకేషన్ షేర్ చేయండి."},
	},
}

func reminderText(locale, key, other, at string) (string, string) {
	t := reminderTexts[key][lang(locale)]
	return t[0], fmt.Sprintf(t[1], other, at)
}
