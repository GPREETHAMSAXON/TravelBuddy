package i18n

import "fmt"

// messages are the few sentences the server writes itself (matching reasons,
// notification texts). Error responses stay English: clients show their own
// text for each problem code.
var messages = map[string]map[string]string{
	"reason.speaks": {"en": "Speaks %s", "hi": "%s बोलते हैं", "te": "%s మాట్లాడతారు"},
	"reason.into":   {"en": "Into %s", "hi": "%s में रुचि", "te": "%sపై ఆసక్తి"},
	"reason.knows":  {"en": "Knows %s", "hi": "%s की जानकारी", "te": "%s గురించి తెలుసు"},
	"reason.free":   {"en": "Free %s", "hi": "%s खाली", "te": "%s ఖాళీ"},
	"list.and":      {"en": " and ", "hi": " और ", "te": " మరియు "},

	// Recommendation reasons (Phase 10).
	"recommend.similar": {"en": "Because you liked %s", "hi": "क्योंकि आपको %s पसंद आया", "te": "మీకు %s నచ్చింది కాబట్టి"},
	"recommend.popular": {"en": "Popular with travellers", "hi": "यात्रियों में लोकप्रिय", "te": "ప్రయాణికుల్లో ప్రాచుర్యం"},
	"recommend.editors": {"en": "Our pick in %s", "hi": "%s में हमारी पसंद", "te": "%sలో మా ఎంపిక"},

	// Notifications (title and body); bodies take the arguments in order.
	"notify.requested.title":           {"en": "New trip request", "hi": "नई ट्रिप रिक्वेस्ट", "te": "కొత్త ట్రిప్ అభ్యర్థన"},
	"notify.requested.body":            {"en": "%s wants a trip on %s. Answer within 12 hours.", "hi": "%s %s को ट्रिप चाहते हैं। 12 घंटे में जवाब दें।", "te": "%s %s న ట్రిప్ కోరుకుంటున్నారు. 12 గంటల్లో జవాబివ్వండి."},
	"notify.accepted.title":            {"en": "Trip accepted", "hi": "ट्रिप स्वीकार हुई", "te": "ట్రిప్ అంగీకరించబడింది"},
	"notify.accepted.body":             {"en": "%s accepted your trip on %s. Complete payment to confirm it.", "hi": "%s ने %s की आपकी ट्रिप स्वीकार की। पक्का करने के लिए भुगतान करें।", "te": "%s మీ %s ట్రిప్‌ను అంగీకరించారు. నిర్ధారించడానికి చెల్లింపు పూర్తి చేయండి."},
	"notify.paid_traveller.title":      {"en": "Payment received", "hi": "भुगतान मिल गया", "te": "చెల్లింపు అందింది"},
	"notify.paid_traveller.body":       {"en": "Your trip with %s on %s is confirmed.", "hi": "%s के साथ %s की आपकी ट्रिप पक्की है।", "te": "%s తో %s న మీ ట్రిప్ నిర్ధారించబడింది."},
	"notify.paid_buddy.title":          {"en": "Trip confirmed", "hi": "ट्रिप पक्की", "te": "ట్రిప్ నిర్ధారించబడింది"},
	"notify.paid_buddy.body":           {"en": "%s paid. The trip on %s is confirmed.", "hi": "%s ने भुगतान किया। %s की ट्रिप पक्की है।", "te": "%s చెల్లించారు. %s న ట్రిప్ నిర్ధారించబడింది."},
	"notify.confirmed.title":           {"en": "Trip confirmed", "hi": "ट्रिप पक्की", "te": "ట్రిప్ నిర్ధారించబడింది"},
	"notify.confirmed.body":            {"en": "%s accepted. Your trip on %s is confirmed.", "hi": "%s ने स्वीकार किया। %s की आपकी ट्रिप पक्की है।", "te": "%s అంగీకరించారు. %s న మీ ట్రిప్ నిర్ధారించబడింది."},
	"notify.buddy_booked.title":        {"en": "Buddy no longer free", "hi": "बडी अब खाली नहीं", "te": "బడ్డీ ఇప్పుడు ఖాళీగా లేరు"},
	"notify.buddy_booked.body":         {"en": "%s took another trip at %s. Try another buddy for that time.", "hi": "%s ने %s पर दूसरी ट्रिप ले ली। उस समय के लिए कोई दूसरा बडी चुनें।", "te": "%s %s కు వేరే ట్రిప్ తీసుకున్నారు. ఆ సమయానికి మరో బడ్డీని ఎంచుకోండి."},
	"notify.declined.title":            {"en": "Request declined", "hi": "रिक्वेस्ट अस्वीकार", "te": "అభ్యర్థన తిరస్కరించబడింది"},
	"notify.declined.body":             {"en": "%s can't make it on %s. Try another buddy.", "hi": "%s %s को नहीं आ पाएँगे। कोई दूसरा बडी चुनें।", "te": "%s %s న రాలేరు. మరో బడ్డీని ఎంచుకోండి."},
	"notify.expired_traveller.title":   {"en": "Request expired", "hi": "रिक्वेस्ट की समय-सीमा ख़त्म", "te": "అభ్యర్థన గడువు ముగిసింది"},
	"notify.expired_traveller.body":    {"en": "%s didn't answer in time for %s. Try another buddy.", "hi": "%s ने %s के लिए समय पर जवाब नहीं दिया। कोई दूसरा बडी चुनें।", "te": "%s %s కోసం సమయానికి జవాబివ్వలేదు. మరో బడ్డీని ఎంచుకోండి."},
	"notify.expired_buddy.title":       {"en": "Request missed", "hi": "रिक्वेस्ट छूट गई", "te": "అభ్యర్థన మిస్ అయింది"},
	"notify.expired_buddy.body":        {"en": "A trip request from %s for %s expired.", "hi": "%s की %s की ट्रिप रिक्वेस्ट की समय-सीमा ख़त्म हो गई।", "te": "%s నుండి %s కోసం వచ్చిన ట్రిప్ అభ్యర్థన గడువు ముగిసింది."},
	"notify.cancelled_traveller.title": {"en": "Trip cancelled", "hi": "ट्रिप रद्द", "te": "ట్రిప్ రద్దయింది"},
	"notify.cancelled_traveller.body":  {"en": "Your trip on %s was cancelled.", "hi": "%s की आपकी ट्रिप रद्द कर दी गई।", "te": "%s న మీ ట్రిప్ రద్దు చేయబడింది."},
	"notify.cancelled_buddy.title":     {"en": "Trip cancelled", "hi": "ट्रिप रद्द", "te": "ట్రిప్ రద్దయింది"},
	"notify.cancelled_buddy.body":      {"en": "The trip on %s was cancelled.", "hi": "%s की ट्रिप रद्द कर दी गई।", "te": "%s న ట్రిప్ రద్దు చేయబడింది."},
	"notify.cancelled_by.title":        {"en": "Trip cancelled", "hi": "ट्रिप रद्द", "te": "ట్రిప్ రద్దయింది"},
	"notify.cancelled_by.body":         {"en": "%s cancelled the trip on %s.", "hi": "%s ने %s की ट्रिप रद्द कर दी।", "te": "%s %s న ట్రిప్‌ను రద్దు చేశారు."},
	"notify.started.title":             {"en": "Trip started", "hi": "ट्रिप शुरू", "te": "ట్రిప్ మొదలైంది"},
	"notify.started.body":              {"en": "%s started your trip. Enjoy!", "hi": "%s ने आपकी ट्रिप शुरू की। आनंद लें!", "te": "%s మీ ట్రిప్ మొదలుపెట్టారు. ఆనందించండి!"},
	"notify.completed_traveller.title": {"en": "How was your trip?", "hi": "आपकी ट्रिप कैसी रही?", "te": "మీ ట్రిప్ ఎలా జరిగింది?"},
	"notify.completed_traveller.body":  {"en": "Your trip with %s is complete.", "hi": "%s के साथ आपकी ट्रिप पूरी हुई।", "te": "%s తో మీ ట్రిప్ పూర్తయింది."},
	"notify.completed_buddy.title":     {"en": "Trip complete", "hi": "ट्रिप पूरी", "te": "ట్రిప్ పూర్తయింది"},
	"notify.completed_buddy.body":      {"en": "Your trip with %s is complete.", "hi": "%s के साथ आपकी ट्रिप पूरी हुई।", "te": "%s తో మీ ట్రిప్ పూర్తయింది."},
	"notify.disputed.title":            {"en": "Problem reported", "hi": "समस्या दर्ज हुई", "te": "సమస్య నమోదైంది"},
	"notify.disputed.body":             {"en": "A problem was reported on trip %s. Support will contact you.", "hi": "ट्रिप %s पर एक समस्या दर्ज की गई है। सपोर्ट टीम आपसे संपर्क करेगी।", "te": "ట్రిప్ %s పై సమస్య నమోదైంది. సపోర్ట్ బృందం మిమ్మల్ని సంప్రదిస్తుంది."},
	"notify.payment_failed.title":      {"en": "Payment didn't go through", "hi": "भुगतान नहीं हो पाया", "te": "చెల్లింపు జరగలేదు"},
	"notify.payment_failed.body":       {"en": "%s for trip %s was not charged. Tap to try again before the request expires.", "hi": "ट्रिप %[2]s के लिए %[1]s नहीं कटे। अनुरोध खत्म होने से पहले फिर से कोशिश करें।", "te": "ట్రిప్ %[2]s కోసం %[1]s చెల్లింపు జరగలేదు. అభ్యర్థన ముగిసేలోపు మళ్ళీ ప్రయత్నించండి."},
	"notify.refund.title":              {"en": "Refund issued", "hi": "रिफ़ंड भेजा गया", "te": "రీఫండ్ పంపబడింది"},
	"notify.refund.body":               {"en": "%s for trip %s is on its way back to you. Banks take 5 to 7 working days.", "hi": "ट्रिप %[2]s के %[1]s आपको वापस भेजे जा रहे हैं। बैंक में 5 से 7 कार्यदिवस लगते हैं।", "te": "ట్రిప్ %[2]s కు చెందిన %[1]s మీకు తిరిగి వస్తోంది. బ్యాంకుకు 5 నుండి 7 పని దినాలు పడుతుంది."},
	"notify.payout.title":              {"en": "Payout released", "hi": "भुगतान जारी", "te": "చెల్లింపు విడుదలైంది"},
	"notify.payout.body":               {"en": "%s for trip %s is on its way to your bank.", "hi": "ट्रिप %[2]s के %[1]s आपके बैंक में भेजे जा रहे हैं।", "te": "ట్రిప్ %[2]s కు చెందిన %[1]s మీ బ్యాంకుకు వస్తోంది."},
	"notify.review.title":              {"en": "New review", "hi": "नया रिव्यू", "te": "కొత్త రివ్యూ"},
	"notify.review.body":               {"en": "You got a %d-star review for trip %s.", "hi": "ट्रिप %[2]s के लिए आपको %[1]d-स्टार रिव्यू मिला।", "te": "ట్రిప్ %[2]s కు మీకు %[1]d-స్టార్ రివ్యూ వచ్చింది."},
}

// T formats message key in locale, falling back to English; an unknown key
// is returned as is so a missing message shows up in testing.
func T(locale, key string, args ...any) string {
	m, ok := messages[key]
	if !ok {
		return key
	}
	f, ok := m[locale]
	if !ok {
		f = m[Default]
	}
	if len(args) == 0 {
		return f
	}
	return fmt.Sprintf(f, args...)
}
