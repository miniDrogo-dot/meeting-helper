# 隐私说明 / Privacy

## 中文

- **声音：** 只在内存里处理，听完就丢，从不写进硬盘。
- **字幕、翻译、分析：** 只在内存里，关掉程序就没了。只有你点“存成文字”才会存成一个文件，放在下载文件夹。
- **你的声音样本：** 录音不保存，只留 192 个数字（voice.json），用来比对，不能还原成声音。设置里可以删。
- **我的资料、题库：** 只存在你的电脑上。
- **联网：** 只在你点“下载”时连 huggingface.co 取模型。识别、翻译、分析都在你的电脑上跑，说话内容不发到任何地方。程序不收集使用情况。
- **日志：** log.txt 只记时间和报错，不记说了什么。
- **面试排练的“念出题目”：** 只用电脑自带的本地语音。

数据都在 %LocalAppData%\MeetingHelper。删掉这个文件夹和程序文件夹，就什么都不剩了。

**别人的声音也是别人的信息。** 给会议做文字记录前，请先告诉在场的人，并看一下公司的规定和当地的法律。

## English

- **Audio** is processed in memory and thrown away. It is never written to disk.
- **Captions, translations and analysis** stay in memory and are gone when the program closes, unless you press “存成文字” (save as text), which puts one file in your Downloads folder.
- **Your voice sample** is not kept as a recording, only as 192 numbers (voice.json) used for comparison. You can delete it in Settings.
- **Your notes and question bank** stay on your computer.
- **Network:** the program contacts huggingface.co only when you press a download button. Speech, translation and analysis all run locally. There is no telemetry.
- **log.txt** holds times and errors, never what was said.

Everything is in %LocalAppData%\MeetingHelper. Delete that folder and the program folder and nothing is left.

**Other people's speech is their information.** Before you transcribe a meeting, tell the people in it, and check your employer's rules and local law.
