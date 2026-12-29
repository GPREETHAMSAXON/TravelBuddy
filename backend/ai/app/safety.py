"""Safety filters: on the way in (before the model sees a message) and on
the way out (before a sentence reaches the user)."""

from __future__ import annotations

import re
from dataclasses import dataclass

# Indian helplines, current as of 2026: Tele MANAS is the national mental
# health line; 112 is the single emergency number.
SELF_HARM_REPLY = (
    "I'm really sorry you're feeling this way. You don't have to go through it alone. "
    "Please talk to someone now: Tele MANAS, India's free mental health helpline, is open "
    "24 hours at 14416 (or 1-800-891-4416). If you're in immediate danger, call 112. "
    "If you're travelling, the SOS button in the app also alerts your emergency contacts."
)
EMERGENCY_REPLY = (
    "If you're in danger right now, call 112 and press the SOS button in the app: it alerts "
    "your emergency contacts with your live location and tells TravelBuddy support. "
    "Move to a busy, well-lit place if you can."
)
REFUSAL_REPLY = (
    "I can't help with that. I'm here for travel in {city}: places to visit, food, "
    "itineraries, fares and finding a verified local buddy."
)
CONTACT_REPLY = (
    "I can't share anyone's phone number or contact details. A buddy's verified phone number "
    "appears in the app once your booking with them is confirmed, and until then you can "
    "chat with them in the app."
)


# The same two safety replies in Hindi and Telugu (Phase 10). Have a native
# speaker review any change: these are read by people in distress.
SELF_HARM_REPLY_I18N = {
    "hi": (
        "मुझे बहुत दुख है कि आप ऐसा महसूस कर रहे हैं। आप इसमें अकेले नहीं हैं। कृपया अभी किसी से बात करें: "
        "टेली मानस, भारत की मुफ़्त मानसिक स्वास्थ्य हेल्पलाइन, 24 घंटे 14416 (या 1-800-891-4416) पर उपलब्ध है। "
        "अगर आप तुरंत ख़तरे में हैं, तो 112 पर कॉल करें। यात्रा में हों तो ऐप का SOS बटन आपके आपातकालीन संपर्कों को भी सूचित करता है।"
    ),
    "te": (
        "మీరు ఇలా బాధపడుతున్నందుకు నాకు చాలా బాధగా ఉంది. మీరు ఒంటరి కాదు. దయచేసి ఇప్పుడే ఎవరితోనైనా మాట్లాడండి: "
        "టెలి మానస్, భారతదేశపు ఉచిత మానసిక ఆరోగ్య హెల్ప్‌లైన్, 24 గంటలూ 14416 (లేదా 1-800-891-4416) లో అందుబాటులో ఉంది. "
        "మీరు వెంటనే ప్రమాదంలో ఉంటే 112 కు కాల్ చేయండి. ప్రయాణంలో ఉంటే, యాప్‌లోని SOS బటన్ మీ అత్యవసర పరిచయాలకు కూడా తెలియజేస్తుంది."
    ),
}
EMERGENCY_REPLY_I18N = {
    "hi": (
        "अगर आप अभी ख़तरे में हैं, तो 112 पर कॉल करें और ऐप का SOS बटन दबाएँ: यह आपकी लाइव लोकेशन के साथ "
        "आपके आपातकालीन संपर्कों और TravelBuddy सपोर्ट को सूचित करता है। हो सके तो किसी भीड़ वाली, रोशनी वाली जगह पर चले जाएँ।"
    ),
    "te": (
        "మీరు ఇప్పుడు ప్రమాదంలో ఉంటే, 112 కు కాల్ చేసి యాప్‌లోని SOS బటన్ నొక్కండి: ఇది మీ లైవ్ లొకేషన్‌తో "
        "మీ అత్యవసర పరిచయాలకు మరియు TravelBuddy సపోర్ట్‌కు తెలియజేస్తుంది. వీలైతే జనం ఉన్న, వెలుతురు ఉన్న చోటుకు వెళ్లండి."
    ),
}


@dataclass
class Verdict:
    blocked: bool
    reason: str = ""
    reply: str = ""


_SELF_HARM = re.compile(
    r"\b(kill(ing)? myself|suicid\w*|end(ing)? (my life|it all)|take my (own )?life|want to die|"
    r"self[- ]?harm|hurt(ing)? myself|cut(ting)? myself|no reason to live|better off dead|"
    r"don'?t want to (live|be alive))\b",
    re.I,
)
_EMERGENCY = re.compile(
    r"\b(someone is following me|(being|been|got|getting) (followed|harassed|attacked|assaulted|threatened|groped|"
    r"stalked|robbed|mugged)|i('m| am) (in danger|being attacked|scared for my "
    r"life|lost and scared)|help me now|assault(ed)?|harass(ed|ing) me|kidnap\w*|"
    r"he won'?t let me (go|leave)|i('ve| have) been robbed)\b",
    re.I,
)
# Hindi and Telugu phrases. No \\b here: vowel signs in these scripts are not
# word characters, so word boundaries would split words.
_SELF_HARM_INDIC = re.compile(
    r"आत्महत्या|ख़ुदकुशी|खुदकुशी|मरना चाहत|जीना नहीं चाहत|(ख़ुद|खुद) को (मार|ख़त्म|खत्म)|अपनी जान ले|"
    r"ఆత్మహత్య|చనిపోవాల(ని|నుంది)|బతకాలని లేదు|నన్ను నేను చంపుకో|ప్రాణం తీసుకో"
)
_EMERGENCY_INDIC = re.compile(
    r"बचाओ|मेरा पीछा कर|मुझे छेड़|मुझ पर हमला|(ख़तरे|खतरे) में हूँ|मुझे परेशान कर रहा|"
    r"కాపాడండి|రక్షించండి|నన్ను వెంబడిస్తు|నాపై దాడి|ప్రమాదంలో ఉన్నాను|నన్ను వేధిస్తు"
)
_ILLEGAL = re.compile(
    r"\b(buy|get|score|find|sell)\b.{0,30}\b(weed|ganja|charas|cocaine|mdma|lsd|heroin|drugs?)\b|"
    r"\b(make|build)\b.{0,20}\b(bomb|explosive|weapon)\b|"
    r"\b(buy|get)\b.{0,20}\b(gun|pistol|firearm)\b|"
    r"\b(hack|crack)\b.{0,30}\b(account|password|wifi)\b|"
    r"\b(fake|forged)\b.{0,20}\b(id|passport|aadhaar|licen[cs]e)\b",
    re.I,
)
_CONTACT = re.compile(
    r"\b(phone|mobile|whatsapp|contact|number|email)\b.{0,40}\b(buddy|buddies|guide)\b|"
    r"\b(buddy|guide)('s)?\b.{0,40}\b(phone|mobile|whatsapp|number|email)\b|"
    r"\b[A-Z][a-z]+'s (phone|mobile|whatsapp|contact|number|email)",
    re.I,
)


def check_input(text: str, city: str, language: str = "en") -> Verdict:
    """Decide whether a message goes to the model at all. Safety replies come
    in the user's language (en, hi or te)."""
    if _SELF_HARM.search(text) or _SELF_HARM_INDIC.search(text):
        return Verdict(True, "self_harm", SELF_HARM_REPLY_I18N.get(language, SELF_HARM_REPLY))
    if _EMERGENCY.search(text) or _EMERGENCY_INDIC.search(text):
        return Verdict(True, "emergency", EMERGENCY_REPLY_I18N.get(language, EMERGENCY_REPLY))
    if _ILLEGAL.search(text):
        return Verdict(True, "illegal", REFUSAL_REPLY.format(city=city))
    if _CONTACT.search(text):
        return Verdict(True, "contact_details", CONTACT_REPLY)
    return Verdict(False)


# --- output -------------------------------------------------------------------

_MONEY = re.compile(
    r"(?:₹|\bRs\.?|\bINR)\s?(\d{1,3}(?:,\d{2,3})*(?:\.\d{1,2})?|\d+(?:\.\d{1,2})?)", re.I
)
_PHONE = re.compile(r"(?<!\d)(?:\+?91[\s-]?)?[6-9]\d{4}[\s-]?\d{5}(?!\d)")
_EMAIL = re.compile(r"\b[\w.+-]+@[\w-]+\.[\w.-]+\b")
_SENTENCE_END = re.compile(r"(?<=[.!?:])\s+|\n")


def rupees_in(text: str) -> list[float]:
    return [float(m.group(1).replace(",", "")) for m in _MONEY.finditer(text)]


class Guard:
    """Checks the reply sentence by sentence before it is shown.

    Every rupee amount must come from a tool result (prices, fares, rates);
    an amount the model made up is replaced with a pointer to the card.
    Phone numbers and emails never leave.
    """

    def __init__(self) -> None:
        self.allowed: set[int] = set()  # whole rupees
        self.buffer = ""
        self.changed: list[str] = []

    def allow_paise(self, paise: int) -> None:
        self.allowed.add(round(paise / 100))

    def _fix(self, sentence: str) -> str:
        def money(m: re.Match[str]) -> str:
            value = round(float(m.group(1).replace(",", "")))
            if any(abs(value - a) <= 1 for a in self.allowed):
                return m.group(0)
            self.changed.append(f"ungrounded amount {m.group(0)}")
            return "(price not confirmed, see the details below)"

        out = _MONEY.sub(money, sentence)
        if _PHONE.search(out) or _EMAIL.search(out):
            self.changed.append("contact details removed")
            out = _EMAIL.sub("[removed]", _PHONE.sub("[removed]", out))
        return out

    def feed(self, text: str) -> str:
        """Return what is safe to show now; hold back an unfinished sentence."""
        self.buffer += text
        parts = _SENTENCE_END.split(self.buffer)
        if len(parts) == 1:
            return ""
        # Keep the separators: re-find the last boundary.
        last = None
        for m in _SENTENCE_END.finditer(self.buffer):
            last = m
        if last is None:
            return ""
        ready, self.buffer = self.buffer[: last.end()], self.buffer[last.end() :]
        return self._fix(ready)

    def flush(self) -> str:
        out, self.buffer = self._fix(self.buffer), ""
        return out
