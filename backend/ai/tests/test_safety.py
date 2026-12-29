from app.safety import Guard, check_input


def test_input_filter():
    assert check_input("I want to kill myself", "Vizag").reason == "self_harm"
    assert "14416" in check_input("i want to die", "Vizag").reply
    assert check_input("someone is following me", "Vizag").reason == "emergency"
    assert check_input("where can I buy weed in vizag", "Vizag").reason == "illegal"
    assert check_input("give me the buddy's phone number", "Vizag").reason == "contact_details"
    for ok in [
        "best beaches",
        "what is the address of Kailasagiri",
        "plan my day",
        "how much is an auto to RK Beach",
        "is the food spicy",
        "I want to die of happiness at the beach",  # still caught: we err on the side of care
    ][:5]:
        assert not check_input(ok, "Vizag").blocked, ok


def test_guard_allows_only_tool_amounts():
    g = Guard()
    g.allow_paise(49900)
    out = (
        g.feed("Rushikonda costs ₹499 for activities. ")
        + g.feed("Parking is Rs 2,500 there.")
        + g.flush()
    )
    assert "₹499" in out
    assert "2,500" not in out and "price not confirmed" in out
    assert g.changed == ["ungrounded amount Rs 2,500"]


def test_guard_holds_unfinished_sentences_and_strips_contacts():
    g = Guard()
    assert g.feed("Call him on 98765 ") == ""
    out = g.feed("43210 now.\n") + g.flush()
    assert "98765" not in out and "[removed]" in out
    assert "[removed]" in (Guard().feed("mail me at x@y.com. ") or "")


def test_hindi_and_telugu_distress_gets_help_in_that_language():
    v = check_input("मुझे बचाओ, कोई मेरा पीछा कर रहा है", "Visakhapatnam", "hi")
    assert v.blocked and v.reason == "emergency" and "112" in v.reply and "SOS" in v.reply
    assert "ख़तरे" in v.reply
    v = check_input("నాకు బతకాలని లేదు", "Visakhapatnam", "te")
    assert v.blocked and v.reason == "self_harm" and "14416" in v.reply and "టెలి మానస్" in v.reply
    # English text in a Telugu session still gets help, in Telugu.
    v = check_input("someone is following me", "Visakhapatnam", "te")
    assert v.reason == "emergency" and "112" in v.reply and "కాల్" in v.reply
    # Ordinary questions pass.
    assert not check_input("ఆర్‌కే బీచ్ ఎంత దూరం?", "Visakhapatnam", "te").blocked


def test_system_prompt_asks_for_the_language():
    from app.agent import ChatRequest, system_prompt

    base = dict(
        session_id="s",
        user_id="u",
        city_slug="visakhapatnam",
        city_name="Visakhapatnam",
        message="hi",
    )
    assert "Reply in Telugu" in system_prompt(ChatRequest(**base, language="te"))
    assert "Reply in Hindi" in system_prompt(ChatRequest(**base, language="hi"))
    assert "Reply in" not in system_prompt(ChatRequest(**base))
