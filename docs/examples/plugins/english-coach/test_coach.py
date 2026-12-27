"""不呼叫真的模型。執行：python test_coach.py"""
import coach

calls = []
reply = ""


def fake_ask(prompt):
    calls.append(prompt)
    return reply


coach.ask = fake_ask

for prompt, called in [
    ("i wanna build a shit", True),
    ("/compact", False),
    ("幫我修 this bug please now", False),
    ("ok thanks", False),
]:
    calls.clear()
    coach.advice(prompt)
    assert bool(calls) == called, prompt

for reply, want in [
    ("thinking...\n<show>\nI want to build something.\n• 文法：I 要大寫\n</show>", "I want to build something.\n• 文法：I 要大寫"),
    ("<show></show>", ""),
    ("no tags at all", ""),
    ("<show>Fix the login bug.</show>", ""),  # 和原句相同＝沒有要改的地方
]:
    assert coach.advice("Fix the login bug.") == want, reply

print("ok")
