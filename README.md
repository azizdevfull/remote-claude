# claude-tg-bot

Telegram orqali kompyuteringizdagi **Claude Code**'ni masofadan boshqarish uchun bot. Telegram'da prompt yozasiz, bot uni loyiha papkasida `claude -p` orqali bajaradi va natijani sizga qaytaradi.

Bot Go'da yozilgan, bitta binary fayldan iborat va ~10 MB RAM ishlatadi.

> Tashkilot akkauntida Claude Code'ning o'z Remote Control funksiyasi o'chirilgan bo'lishi mumkin. Bu bot uning o'rnini bosadi. Ishxona akkauntida ishlatishdan oldin admin roziligini oling.

---

## Imkoniyatlar

- Faqat ruxsat berilgan Telegram foydalanuvchilariga javob beradi, qolganlarga jim turadi.
- Suhbat davom etadi: har bir yangi xabar oldingi kontekstni eslaydi (`--resume`).
- Har bir foydalanuvchining sessiyasi va joriy loyihasi alohida saqlanadi. Bot qayta ishga tushganda ham yo'qolmaydi.
- Bir vaqtda faqat bitta Claude vazifasi ishlaydi, shunda ikki sessiya bir xil fayllarni birdan tahrirlamaydi.
- Uzun javoblar bir necha xabarga bo'linadi, juda uzunlari `.md` fayl bo'lib keladi.
- **Jonli ko'rinish:** Claude ishlayotganda bot bitta xabar yuboradi va uni tahrirlab boradi: ishlatilayotgan tool (`🔧 Bash: go test ./...`) va yozilayotgan matn ko'rinib turadi. Tugagach shu xabar yakuniy javobga aylanadi. 20 soniyadan uzoq ishlarda esa javob bildirishnoma kelishi uchun yangi xabar bo'lib keladi.
- Har bir javob oxirida sarflangan vaqt, turnlar soni va narx ko'rsatiladi.
- Vaqt chegarasi bor (standart 30 daqiqa). `/stop` vazifani darhol to'xtatadi.
- `ALLOWED_TOOLS` dagi buyruqlar so'ramasdan bajariladi. Qolganlari uchun bot Telegram'da **✅ Ruxsat / ❌ Rad** tugmalari bilan so'raydi.
- Claude variantli savol bersa (`AskUserQuestion`), variantlar tugma bo'lib keladi. O'z javobingizni matn qilib yozsangiz ham bo'ladi.
- Kompyuterdagi Claude Code'ga "natijani telegramga yubor" desangiz, natija botga keladi va suhbatni botdan davom ettirasiz (`telegram_notify` MCP tool).
- Faylni Telegram'ga yuklash: "logni telegramga yubor" desangiz, Claude faylni hujjat qilib yuboradi (`telegram_send_file` MCP tool, 50 MB gacha). Kompyuterda ham, bot vazifasi ichida ham ishlaydi.

---

## Talablar

| Nima | Izoh |
|---|---|
| Linux yoki Windows'da WSL2 | systemd yoqilgan bo'lishi kerak (avtomatik ishga tushirish uchun) |
| Go 1.22+ | faqat build qilish uchun |
| Claude Code CLI | o'rnatilgan va login qilingan (`claude` terminalda ishlashi kerak) |
| Telegram bot token | [@BotFather](https://t.me/BotFather)'dan olinadi |
| Telegram user ID | [@userinfobot](https://t.me/userinfobot)'dan olinadi |

Tekshirish:

```bash
go version
claude --version
claude -p "salom"        # javob qaytsa, login joyida
```

---

## Tez boshlash

```bash
cd ~/personal/claude-tg-bot
make env          # .env yaratadi
nano .env         # TELEGRAM_TOKEN va ALLOWED_USER_IDS ni yozing
make run          # qo'lda sinash (Ctrl+C bilan to'xtating)
make setup        # build + systemd service o'rnatish + ishga tushirish
```

Keyin WSL'da bo'lsangiz, [6-qadam](#6-windows-yonganda-wslni-ishga-tushirish-faqat-wsl2-uchun)ni bajaring.

---

## Make buyruqlari

| Buyruq | Vazifasi |
|---|---|
| `make` | binary'ni build qilish |
| `make run` | build qilib, terminalda ishga tushirish |
| `make env` | `.env.example` dan `.env` yaratish (bor bo'lsa tegmaydi) |
| `make setup` | birinchi o'rnatish: `.env` tekshiruvi, build, service o'rnatish va yoqish |
| `make install` | systemd service'ni o'rnatish, boot'da yoqish va ishga tushirish |
| `make uninstall` | service'ni to'xtatish, o'chirish va olib tashlash |
| `make start` / `make stop` | service'ni ishga tushirish yoki to'xtatish |
| `make restart` | qayta build qilib, service'ni qayta ishga tushirish |
| `make status` | service holati |
| `make logs` | jonli loglar |
| `make mcp` | `telegram` MCP server'ni Claude Code'ga ulash (barcha loyihalar uchun) |
| `make mcp-remove` | uni uzish |
| `make enable` / `make disable` | boot'da avtomatik yonishini yoqish yoki o'chirish |
| `make clean` | binary'ni o'chirish |
| `make help` | shu ro'yxat |

`install`, `uninstall`, `start`, `stop`, `restart`, `enable` va `disable` `sudo` so'raydi.

---

## O'rnatish (batafsil)

### 1. Build qilish

```bash
cd ~/personal/claude-tg-bot
make
```

### 2. Telegram bot yaratish

1. Telegram'da [@BotFather](https://t.me/BotFather)'ni oching va `/newbot` yuboring.
2. Botga nom va username bering (username `bot` bilan tugashi kerak).
3. BotFather bergan token'ni nusxalang: `123456789:AA...` ko'rinishida bo'ladi.
4. [@userinfobot](https://t.me/userinfobot)'ga yozing va o'z raqamli ID'ingizni oling.
5. O'z botingizni oching va **Start** tugmasini bosing. Busiz bot sizga birinchi bo'lib xabar yubora olmaydi.

### 3. `.env` faylini sozlash

```bash
make env
nano .env
```

Kamida ikkita qiymatni to'ldiring:

```ini
TELEGRAM_TOKEN=123456789:AA...
ALLOWED_USER_IDS=111111111
```

Barcha sozlamalar quyidagi [Sozlamalar](#sozlamalar) bo'limida.

> `.env` faylini hech qachon git'ga commit qilmang va hech kimga yubormang. U `.gitignore`'da bor.

### 4. Qo'lda sinab ko'rish

```bash
make run
```

Telegram'ga **"🟢 Bot ishga tushdi"** xabari kelishi kerak. Botga biror prompt yozib ko'ring, masalan `bu loyihada qanday fayllar bor?`. Ishlasa, `Ctrl+C` bilan to'xtating.

### 5. Avtomatik ishga tushirish (systemd)

Bot Linux/WSL ishga tushganda o'zi yonsin va qulasa qayta ishga tushsin:

```bash
make setup
```

`make setup` `.env` to'ldirilganini tekshiradi, binary'ni build qiladi, `claude-tg-bot.service.in` shablonidan service faylini yaratadi va uni `/etc/systemd/system/` ga o'rnatib yoqadi. Foydalanuvchi nomi, papka yo'li va `PATH` (`claude` va `go` qayerdaligi) avtomatik qo'yiladi, shuning uchun boshqa kompyuterda ham qo'lda tahrirlash shart emas.

Holatni ko'rish:

```bash
make status
make logs
```

### 6. Windows yonganda WSL'ni ishga tushirish (faqat WSL2 uchun)

WSL o'zi avtomatik yonmaydi: Windows'ga kirilganda uni ishga tushirish kerak. WSL ichidagi systemd keyin botni o'zi yoqadi.

Avval WSL'da `/etc/wsl.conf` faylida systemd yoqilganini tekshiring:

```ini
[boot]
systemd=true
```

Keyin Windows'da:

1. **Task Scheduler**'ni oching va **Create Task...** ni bosing.
2. **General** bo'limida nom kiriting (masalan `WSL claude-tg-bot`) va **Run whether user is logged on or not** ni belgilang.
3. **Triggers** bo'limida: New, keyin **At log on**.
4. **Actions** bo'limida: New, keyin:
   - Program: `wsl.exe`
   - Arguments: `-d Ubuntu-24.04 --exec sleep infinity`

   Distributiv nomini PowerShell'da `wsl -l -v` bilan tekshiring.
5. **Conditions** bo'limida **Start the task only if the computer is on AC power** belgisini olib tashlang.
6. **Settings** bo'limida **Stop the task if it runs longer than** belgisini olib tashlang.

`sleep infinity` WSL'ni doim ochiq ushlab turadi, aks holda WSL bir muddat ishlatilmasa o'chib qoladi.

### 7. Kompyuter uxlab qolmasin

Windows'da **Settings, System, Power** bo'limiga kiring va **Sleep** ni **Never** qiling. Uxlab qolgan kompyuter promptlarga javob bermaydi.

---

## Ishlatish

Botga oddiy matn yozsangiz, u prompt sifatida joriy loyihada bajariladi. Masalan:

```
main.go'dagi xatolarni top va tuzat
testlarni ishga tushir va natijani ayt
README'ga o'rnatish bo'limini qo'sh, keyin commit qil
```

Claude ishlayotganda chatda "typing..." ko'rinadi. Tugagach javob keladi:

```
✅ Tuzatdim: handler.go'da nil tekshiruvi yo'q edi ...

— 42s · 6 turn · $0.084
```

`✅` muvaffaqiyatni, `⚠️` Claude xato bilan tugaganini, `❌` esa bot yoki CLI darajasidagi xatoni bildiradi.

### Buyruqlar

| Buyruq | Vazifasi |
|---|---|
| `/help` | buyruqlar ro'yxati |
| `/new` | yangi sessiya boshlash (oldingi kontekst unutiladi) |
| `/stop` | ishlayotgan vazifangizni to'xtatish |
| `/status` | uptime, joriy loyiha, sessiya ID, kim ishlayapti |
| `/pwd` | joriy loyiha papkasi |
| `/ls` | `ROOT_DIR` ichidagi loyihalar ro'yxati |
| `/cd <nom>` | loyihani almashtirish, masalan `/cd keden-bot` (yangi sessiya boshlanadi) |
| `/diff` | joriy loyihada `git diff --stat` |
| `/pc` | joriy sessiyani kompyuterda ochish buyrug'ini beradi (`claude --resume <id>`) |
| `/attach <id>` | kompyuterda boshlangan sessiyaga botni ulaydi |

### Qanday ishlashi haqida

- Har bir xabar shu buyruqni ishga tushiradi:
  `claude -p --output-format stream-json --verbose --include-partial-messages --permission-mode <mode> --allowedTools ... --resume <session>`
- Prompt `stdin` orqali uzatiladi, shuning uchun `-` bilan boshlangan matn flag bo'lib o'qilmaydi.
- Bitta vazifa ishlayotganda boshqa xabar kelsa, bot "oldingi vazifa hali ishlayapti" deb javob beradi.
- Har bir foydalanuvchining holati `~/.config/claude-tg-bot/state.json` faylida saqlanadi.

### Bot va kompyuter o'rtasida sessiyani almashish

Bot ochgan sessiyalar kompyuterdagi `claude` ning `/resume` ro'yxatida **chiqmaydi**: Claude Code u ro'yxatda faqat terminalda ochilgan sessiyalarni ko'rsatadi. Lekin sessiya diskda saqlanadi va ID bilan ochiladi.

- **Botdan kompyuterga:** botga `/pc` yozing. U shunday buyruq qaytaradi:
  `cd /home/azizbek/personal/azeme && claude --resume 0c726e5b-...`
  Uni kompyuterda terminalga qo'ying.
- **Kompyuterdan botga:** kompyuterda Claude ichida `/status` bilan sessiya ID'sini ko'ring. Botda avval `/cd <loyiha>`, keyin `/attach <id>` qiling.

Bitta sessiyaga ikkala tomondan bir vaqtda yozmang: suhbat tarixi aralashib ketadi.

### Kompyuterdan vazifa berib, natijani botda olish

Bir martalik sozlash (bot service ishlab turgan bo'lishi kerak):

```bash
make mcp
```

Bu `claude mcp add --scope user telegram -- <papka>/claude-tg-bot mcp` ni bajaradi. Endi kompyuterda Claude Code'ga shunday yozasiz:

> testlarni tuzat, tugagach natijani telegramga yubor

Claude ishni tugatib, `telegram_notify` tool'ini chaqiradi. Shunda:

1. Natija botda "💻 Kompyuterdagi Claude" sarlavhasi bilan keladi.
2. Bot shu sessiyani o'zi `/attach` qiladi va loyihani o'sha papkaga o'tkazadi.
3. Botga keyingi yozgan xabaringiz shu suhbatni davom ettiradi.

Qanday ishlaydi: Claude Code `claude-tg-bot mcp` jarayonini ishga tushiradi. U sessiya ID'sini `~/.claude/sessions/<pid>.json` dan oladi va natijani botga `~/.config/claude-tg-bot/notify.sock` unix socket orqali beradi (faqat sizning foydalanuvchingiz ulana oladi). Telegram'ga xabarni botning o'zi yuboradi.

Eslatmalar:

- Tool birinchi marta ruxsat so'raydi. So'ramasin desangiz, `~/.claude/settings.json` dagi `permissions.allow` ga `mcp__telegram__telegram_notify` ni qo'shing.
- Sessiya faqat loyiha `ROOT_DIR` ichida bo'lsa ulanadi. Bo'lmasa xabar baribir keladi, lekin sessiya ulanmaydi.
- Bot shu payt boshqa vazifani bajarayotgan bo'lsa ham sessiya ulanmaydi, xabarda sababi yoziladi.
- Natija kelgach, kompyuterdagi oynada shu sessiyaga yozmang (yoki uni yoping): endi suhbat botda davom etadi.

### Faylni Telegram'ga yuborish

`make mcp` dan keyin kompyuterdagi Claude Code'da `telegram_send_file` tool'i ham bor:

> build qilib, binary'ni telegramga yubor

- Fayl botdan hujjat bo'lib keladi (yuboriladigan foydalanuvchi: `NOTIFY_USER_ID`). Izoh (caption) ixtiyoriy.
- `telegram_notify` dan farqi: sessiyani botga ulamaydi, bir necha marta chaqirish mumkin.
- Bot vazifasi ichida ham ishlaydi: botga "go.sum faylini yubor" deb yozsangiz, fayl shu chatga keladi. Bu tool vazifalarda ruxsat so'ramaydi.
- Cheklov: oddiy fayl, bo'sh emas, 50 MB gacha (Telegram Bot API chegarasi).
- Kompyuterda ruxsat so'ramasin desangiz, `permissions.allow` ga `mcp__telegram__telegram_send_file` ni qo'shing.

---

## Sozlamalar

Barcha sozlamalar `.env` faylida. Bot `.env` ni avval binary yonidan, keyin joriy papkadan o'qiydi. Haqiqiy environment o'zgaruvchilari `.env` qiymatlaridan ustun turadi.

| O'zgaruvchi | Standart | Izoh |
|---|---|---|
| `TELEGRAM_TOKEN` | **majburiy** | BotFather token |
| `ALLOWED_USER_IDS` | **majburiy** | ruxsat berilgan ID'lar, vergul bilan: `111,222` |
| `PROJECT_DIR` | `~/personal` | yangi foydalanuvchining boshlang'ich loyihasi |
| `ROOT_DIR` | `~/personal` | `/cd` faqat shu papka ichida ishlaydi |
| `CLAUDE_BIN` | `~/.local/bin/claude` | `claude` binary yo'li |
| `TIMEOUT_MINUTES` | `30` | bitta vazifaning maksimal vaqti |
| `PERMISSION_MODE` | `acceptEdits` | Claude Code ruxsat rejimi |
| `ALLOWED_TOOLS` | bo'sh | ruxsat etilgan toollar, vergul bilan |
| `BLOCKED_TOOLS` | bo'sh | taqiqlangan toollar, vergul bilan |
| `STREAM` | `true` | `false` bo'lsa jonli xabar o'rniga faqat "typing..." ko'rsatiladi |
| `NOTIFY_USER_ID` | yagona foydalanuvchi | kompyuterdan yuborilgan natijalar kimga borishi (bir nechta ID bo'lsa majburiy) |
| `NOTIFY_SOCKET` | `~/.config/claude-tg-bot/notify.sock` | MCP tool va bot o'rtasidagi socket |
| `STATE_FILE` | `~/.config/claude-tg-bot/state.json` | sessiyalar saqlanadigan fayl |

### Ruxsatlar (`ALLOWED_TOOLS` / `BLOCKED_TOOLS`)

- `ALLOWED_TOOLS` dagi toollar so'ramasdan ishlaydi.
- `BLOCKED_TOOLS` dagi toollar so'ramasdan rad etiladi.
- Qolgan har qanday tool uchun bot Telegram'da so'raydi: buyruq yoki fayl yo'li, **✅ Ruxsat** va **❌ Rad** tugmalari bilan. Tugma o'rniga matn yozsangiz, so'rov rad etiladi va matningiz Claude'ga izoh bo'lib boradi (masalan: "yo'q, avval testlarni yur").
- Claude variantli savol bersa, har bir variant tugma bo'lib keladi. Bir nechta tanlash mumkin bo'lsa, tanlab «Tayyor» ni bosasiz. Ro'yxatda yo'q javob uchun **✍️ Boshqa** ni bosib (yoki shunchaki) matn yozing.
- Javob kutilayotganda `/stop` yoki vaqt tugashi so'rovni yopadi.

Bu `claude -p --permission-prompt-tool` orqali ishlaydi: har bir vazifada bot o'z binary'sini `tgbot` MCP server qilib ulaydi va Claude Code ruxsat so'rovlarini unga beradi.

Misol (`.env.example` dagi standart qiymat):

```ini
ALLOWED_TOOLS=Read,Edit,Write,Glob,Grep,Bash(go build:*),Bash(go test:*),Bash(git status:*),Bash(git diff:*),Bash(git log:*),Bash(git add:*),Bash(git commit:*)
BLOCKED_TOOLS=Bash(rm:*),Bash(git push:*),Bash(sudo:*),Bash(curl:*),Bash(wget:*)
```

Yangi buyruq kerak bo'lsa (masalan `npm install`), uni `Bash(npm install:*)` ko'rinishida `ALLOWED_TOOLS` ga qo'shing va botni qayta ishga tushiring:

```bash
make restart
```

`BLOCKED_TOOLS` har doim `ALLOWED_TOOLS` dan ustun turadi.

---

## Xavfsizlik

**Bu bot kompyuteringizda kod ishga tushiradi.** Token yoki ruxsat berilgan Telegram akkaunti begona qo'lga tushsa, kompyuteringiz ham o'sha odam qo'liga o'tadi.

- `ALLOWED_USER_IDS` ga faqat ishonchli odamlarni qo'shing. Ularning har biri sizning Claude akkauntingiz va limitingizdan foydalanadi.
- `.env` fayliga `chmod 600` qo'ying va uni hech qayerga yubormang.
- Token sizib ketsa, BotFather'da `/revoke` qiling va `.env` ga yangisini yozing.
- `ROOT_DIR` ni iloji boricha tor qiling: butun `$HOME` emas, faqat loyihalar papkasi.
- `PERMISSION_MODE=bypassPermissions` va `--dangerously-skip-permissions` ni ishlatmang.
- Promptlar, kod parchalari va javoblar Telegram serverlaridan o'tadi. Maxfiy kod, parol yoki kalitlarni bot orqali so'ramang.
- Telegram akkauntingizda ikki bosqichli tasdiqlash (2FA) yoqilganiga ishonch hosil qiling.

---

## Muammolarni hal qilish

| Belgi | Sabab va yechim |
|---|---|
| Bot umuman javob bermaydi | `make status` ni ishga tushiring. ID'ingiz `ALLOWED_USER_IDS` da borligini tekshiring. |
| "🟢 Bot ishga tushdi" xabari kelmaydi | Botda **Start** bosilmagan, yoki token/ID noto'g'ri. |
| `TELEGRAM_TOKEN is not set` | `.env` topilmadi. Uni binary yoniga qo'ying. |
| `❌ Xato: ... not logged in` | Claude login qilinmagan. Terminalda `claude` ni ishga tushirib, login qiling. |
| `❌ Xato: executable file not found` | `CLAUDE_BIN` yo'li noto'g'ri. `which claude` bilan tekshiring. |
| Claude "ruxsat yo'q" deydi | Kerakli tool `ALLOWED_TOOLS` da yo'q. Uni qo'shing. |
| `⌛ Vaqt tugadi` | Vazifa juda uzoq ishladi. Uni bo'lib bering yoki `TIMEOUT_MINUTES` ni oshiring. |
| Kompyuter qayta yonganda bot yonmaydi | Task Scheduler vazifasini va `systemctl is-enabled claude-tg-bot` ni tekshiring, kerak bo'lsa `make enable`. |
| `make setup` "Fill TELEGRAM_TOKEN..." deydi | `.env` da token yoki ID bo'sh. |
| Remote Control xatosi | Bu boshqa funksiya. Bot unga bog'liq emas. |

Loglar:

```bash
journalctl -u claude-tg-bot -n 100 --no-pager
```

---

## Yangilash

```bash
cd ~/personal/claude-tg-bot
git pull                 # agar git'da bo'lsa
make restart
```

## O'chirish

```bash
make uninstall
make clean
rm -rf ~/.config/claude-tg-bot
```

Windows'da Task Scheduler vazifasini ham o'chiring, BotFather'da esa `/deletebot` qiling.

---

## Fayllar

| Fayl | Vazifasi |
|---|---|
| `main.go` | bot: Telegram buyruqlari va `claude -p` ishga tushirish |
| `stream.go` | Claude stream-json'ini o'qish va jonli xabarni tahrirlab borish |
| `perm.go` | ruxsat so'rovlari va Claude savollarini Telegram tugmalari orqali so'rash |
| `notify.go` | `telegram_notify` va `telegram_send_file` MCP server va kompyuterdan botga sessiya uzatish |
| `.env.example` | sozlamalar namunasi |
| `.env` | haqiqiy sozlamalar (git'ga kirmaydi) |
| `Makefile` | build, o'rnatish va service boshqaruvi |
| `claude-tg-bot.service.in` | systemd service shabloni (`make install` to'ldiradi) |
| `~/.config/claude-tg-bot/state.json` | foydalanuvchilar sessiyalari va loyihalari |
