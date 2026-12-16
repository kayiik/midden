"""The assistant's questions as cards in the chat, against the synthetic host.

The host stands in for the App: it emits the question events the App relays
from the kernel and takes the answers the page posts. No kernel or model runs.
"""

from playwright.sync_api import expect

from test_frontend import BrowserCase


AUDIENCE = dict(header="Audience", question="Who is the article for?", options=[
    dict(label="Developers", description="People who build with it", recommended=True),
    dict(label="Managers", description="People who decide on it")])
SECTIONS = dict(header="Sections", question="Which sections should it have?", multiple=True, options=[
    dict(label="Setup", description="How to install it"),
    dict(label="Results", description="What it found"),
    dict(label="Costs", description="What it cost")])


class QuestionTests(BrowserCase):
    def ask(self, question_id, *questions, **fields):
        self.host.emit("question", questionId=question_id, questions=list(questions),
                       expiresAt="2026-10-14T09:30:00Z", **fields)
        return self.page.locator(".question-card").filter(has_text=questions[0]["question"])

    def answers_posted(self, question_id):
        return [call[2] for call in self.host.calls if call[:2] == ("POST", f"/api/questions/{question_id}")]

    def test_questions_show_as_cards_in_the_chat_and_the_answers_go_back(self):
        self.host.routes["POST", "/api/questions/q1"] = lambda *_: dict(accepted=True)
        self.open()
        self.start_turn()
        self.host.emit("delta", text="Before I write it:")
        card = self.ask("q1", AUDIENCE, SECTIONS)
        expect(card).to_be_visible()
        expect(card).to_contain_text("Midden asks 2 questions")
        expect(card).to_contain_text("Waiting for your answer until")
        # The card follows the reply so far, in the conversation.
        self.assertTrue(self.page.evaluate("""() => {
            const reply = [...document.querySelectorAll("#messages .message.assistant")].at(-1), card = document.querySelector(".question-card");
            return !!reply && reply.textContent.includes("Before I write it:") &&
                !!(reply.compareDocumentPosition(card) & Node.DOCUMENT_POSITION_FOLLOWING);
        }"""))
        audience = card.get_by_role("group", name="Who is the article for?")
        sections = card.get_by_role("group", name="Which sections should it have? (choose any)")
        expect(audience.get_by_role("radio")).to_have_count(2)
        expect(sections.get_by_role("checkbox")).to_have_count(3)
        expect(audience.locator(".question-option").filter(has_text="Developers")).to_contain_text("Recommended")
        expect(audience.get_by_role("radio", name="Managers")).to_have_accessible_description("People who decide on it")
        expect(self.page.locator("#turnStatus")).to_have_text("Your answer needed")
        expect(self.page.locator("#sessionList [aria-current=true]")).to_contain_text("Midden asks you a question")
        send = card.get_by_role("button", name="Send answer")
        expect(send).to_be_disabled()
        # A second click on the chosen option clears it.
        audience.get_by_role("radio", name="Managers").click()
        audience.get_by_role("radio", name="Managers").click()
        expect(audience.get_by_role("radio", name="Managers")).not_to_be_checked()
        audience.get_by_role("radio", name="Developers").click()
        expect(send).to_be_disabled()
        sections.get_by_role("checkbox", name="Setup").click()
        sections.get_by_role("checkbox", name="Results").click()
        sections.get_by_label("Or in your own words").fill("  keep it short ")
        expect(send).to_be_enabled()
        with self.api_response("POST", "/api/questions/q1"):
            send.click()
        self.assertEqual(self.answers_posted("q1"), [{"answers": [
            {"selected": ["Developers"]}, {"selected": ["Setup", "Results"], "text": "keep it short"}]}])
        expect(card).to_contain_text("Answer sent")
        expect(card.get_by_role("radio", name="Developers")).to_be_disabled()
        expect(send).to_be_hidden()
        self.host.emit("question_result", questionId="q1", status="answered")
        expect(card).to_contain_text("Answered.")
        expect(self.page.locator("#turnStatus")).not_to_have_text("Your answer needed")
        self.screenshot("question-answered.png")
        note = ("> **Midden asked:** Who is the article for?\n>\n> **Your answer:** Developers\n\n"
                "Here is the outline.")
        self.host.emit("message", text=note)
        self.host.emit("turn_done")
        expect(self.page.locator(".question-card")).to_have_count(0)
        expect(self.page.locator("#messages .assistant blockquote").last).to_contain_text("Your answer: Developers")

    def test_a_refused_answer_says_why_and_a_question_can_be_cancelled(self):
        self.host.failures["POST", "/api/questions/q2"] = "the assistant did not take the answer: question 1 takes one option"
        self.open()
        self.start_turn()
        card = self.ask("q2", AUDIENCE)
        expect(card).to_contain_text("Midden asks")
        card.get_by_label("Or in your own words").fill("Both, really")
        with self.api_response("POST", "/api/questions/q2", 409):
            card.get_by_role("button", name="Send answer").click()
        expect(card.get_by_role("alert")).to_have_text("the assistant did not take the answer: question 1 takes one option")
        # The card keeps what was typed, and focus stays on it.
        expect(card.get_by_label("Or in your own words")).to_have_value("Both, really")
        expect(card.get_by_role("button", name="Send answer")).to_be_focused()
        del self.host.failures["POST", "/api/questions/q2"]
        self.host.routes["POST", "/api/questions/q2"] = lambda *_: dict(accepted=True)
        with self.api_response("POST", "/api/questions/q2"):
            card.get_by_role("button", name="Cancel question").click()
        self.assertEqual(self.answers_posted("q2")[-1], {"cancel": True})
        self.host.emit("question_result", questionId="q2", status="cancelled")
        expect(card).to_contain_text("You cancelled the question.")
        expect(card.get_by_role("alert")).to_be_hidden()

    def test_a_question_that_ran_out_or_whose_turn_ended_stops_waiting(self):
        self.open()
        self.start_turn()
        first = self.ask("q3", AUDIENCE)
        self.host.emit("question_result", questionId="q3", status="expired")
        expect(first).to_contain_text("Not answered in time")
        expect(first.get_by_role("button", name="Send answer")).to_be_hidden()
        second = self.ask("q4", SECTIONS)
        expect(second.get_by_role("button", name="Send answer")).to_be_visible()
        self.host.emit("turn_done")
        expect(self.page.locator(".question-card")).to_have_count(0)
        self.assert_no_api_calls("POST", "/api/questions/q4")

    def test_a_waiting_question_comes_back_when_the_page_reloads(self):
        self.host.active = dict(turnId="t1", sessionId="s1")
        self.host.sessions["s1"]["messages"] = [dict(role="user", content="Write it up.", at="2026-01-01T12:00:00Z")]
        self.host.sessions["s1"]["outcomes"] = [dict(turnId="t1", status="running", messageIndex=0, at="2026-01-01T12:00:00Z")]
        self.host.sessions["s1"]["questions"] = [dict(questionId="q5", turnId="t1", questions=[AUDIENCE], expiresAt="2026-10-14T09:30:00Z")]
        self.open("#/assistant/s1")
        card = self.page.locator(".question-card")
        expect(card).to_contain_text("Who is the article for?")
        expect(card.get_by_role("button", name="Send answer")).to_be_disabled()
        expect(self.page.locator("#turnStatus")).to_have_text("Your answer needed")
        # A mobile screen keeps the card readable and its controls reachable.
        self.page.set_viewport_size({"width": 390, "height": 844})
        expect(card).to_be_visible()
        self.assertTrue(self.fits_width())
        box = card.get_by_role("radio", name="Developers").locator("xpath=ancestor::label").bounding_box()
        self.assertGreaterEqual(box["height"], 44)
        self.screenshot("question-mobile.png")
