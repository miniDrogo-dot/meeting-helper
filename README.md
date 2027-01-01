# MeetingHelper 会议助手

[中文说明](README.zh-CN.md)

A Windows program for people who work in English as a second language and find it hard to speak up in meetings. Everything runs on your own computer, with no account and no fee. The interface is in Chinese.

- **Live English captions that tell “me” from “others”.** In online meetings it listens to the microphone and the computer's sound separately. When people share one microphone in a room, it recognises your voice.
- **Automatic Chinese translation** of what others say.
- **Help with speaking up.** Type a thought in Chinese and get an English sentence to say. Ready-made lines for joining in, checking what was meant and buying time. A visible sign when someone asks you something, and when the room is quiet.
- **My notes.** When someone asks about you, it finds the matching facts in notes you wrote. It looks things up and does not make things up.
- **Meeting analysis.** Key points, decisions, questions put to you, your action items.
- **Interview cues.** Face to face or in an online meeting, when a question is asked it shows prompts in real time, with a timer and feedback. Two kinds of prompt can be switched on or off separately: the points you prepared yourself, and LLM cues generated on your own computer from the question, your points and your notes.

## Use

1. Download the zip, extract all of it and open `MeetingHelper.exe`.
2. Follow the three steps on screen: download speech recognition (about 660 MB), download translation (about 1.1 GB), record a sample of your voice.
3. Choose 线上会议 (online meeting) or 面对面 (face to face) and press 开始听 (start).

Needs 64-bit Windows 10 or 11. 16 GB of memory is recommended. Meeting analysis is a further 2.7 GB download.

## Limits

- It understands English speech only.
- Voice recognition makes mistakes on very short phrases and when two people talk at once. Click the label left of a caption to correct it.
- In online meetings, the other participants are not told apart from each other.
- Transcripts and translations contain errors. Confirm important numbers and dates.

## Using it fairly

- Tell people before you transcribe a meeting, and check your employer's rules. See [Privacy](docs/PRIVACY.md).
- Interview cues are visible on screen and the program has no way to hide itself. LLM cues organise your own points and notes; they do not invent your experience. If you want captions, translation or cues in a real interview, tell the interviewers first.

## Build

See [docs/BUILDING.md](docs/BUILDING.md). Components and licences are in [docs/THIRD_PARTY.md](docs/THIRD_PARTY.md). The code of this project is under the MIT licence.
