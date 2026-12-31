🇬🇧 English | 🇫🇷 [Français](README_fr.md)

# Proton contacts in Thunderbird and on Android

**carddav-for-proton** shows the contacts of one or more Proton accounts in
Thunderbird's address book, and lets Thunderbird change them. It is a small
CardDAV service that runs on your own computer, under Linux or Windows:
Thunderbird talks to it as to any CardDAV server, and the service reads and
writes the contacts at Proton, encrypted as Proton keeps them.

Proton Mail Bridge already brings the mail to Thunderbird, but not the
contacts. This program fills that gap.

An Android application, *Contacts Bridge for Proton*, brings the same contacts
into the Contacts application of a phone, and lets you change them there too:
see [the Android application](#the-android-application).

> **To start the program:** run `carddav-for-proton` with no argument; on
> Windows, open `carddav-for-proton-window.exe`.
>
> It opens a window from which everything is done: installing the program and
> its service, signing in to Proton, connecting Thunderbird, the trash of
> deleted contacts, the language. The command line does the same things for
> those who prefer it.

This is an independent project. It is not made, endorsed or supported by
Proton AG.

This document has two parts. The first says what the program does, how to
install it and how to use it. The second, the [technical guide](#part-2--technical-guide),
describes how it works inside.

---

# Part 1 — Overview

## Screenshots

The *Books* tab: one section per Proton account. Each book says which account
it shows, how many contacts it serves, and whether Thunderbird may change it.

![Books](docs/images/books-en.png)

The *Thunderbird* tab gives what Thunderbird asks for when you add the books:
the user name, the location and the password, each with its *Copy* button.

![Thunderbird](docs/images/thunderbird-en.png)

The *Trash* tab: a copy of every contact deleted from Thunderbird is kept here,
and can be put back by importing it.

![Trash](docs/images/trash-en.png)

The *State* tab: whether the service runs, the version of each part, and the
latest lines of the service's journal. Thunderbird's requests are left out of
it, unless *Show Thunderbird's requests* is ticked.

![State](docs/images/state-en.png)

The *Settings* tab: language, installation, the service and its start before
you sign in, the menu entry, the icon, the port.

![Settings](docs/images/settings-en.png)

## What the program does

- **Proton contacts in Thunderbird.** Each Proton account becomes an address
  book in Thunderbird, kept in step in both directions: a contact added or
  changed on the Proton web site or on a phone appears in Thunderbird, and
  the reverse.
- **Several accounts.** One person can show several Proton accounts, each as
  its own book. Several people sharing the computer each run their own
  service, on their own port, with their own sign-ins.
- **Reading first.** A new book is read-only. Writing is turned on, book by
  book, with one checkbox.
- **A trash for deletions.** When Thunderbird deletes a contact, the service
  first keeps a copy of it on the computer. Copies are removed after a number
  of days you choose, or kept until you remove them.
- **Signing in through the browser.** The program never sees your Proton
  password: you sign in on Proton's own page, in the browser of your choice,
  even in another browser profile or on another device.
- **A background service.** The service starts with your session, or with the
  computer if you allow it, and waits for your keyring to be unlocked. It
  bears network changes, such as a VPN that reconnects, and tries again a
  book it could not open.
- **A window and an icon.** Everything is set from the window; an icon in the
  system tray opens it. Every setting has its field or checkbox: nothing
  requires editing a file by hand.
- **Six languages**: English, French, German, Spanish, Italian and Portuguese.

**What it does not do.** Thunderbird keeps its mailing lists only in its
local address books, never in a CardDAV book. Mailing lists therefore stay in
a local address book of Thunderbird; the contacts they hold can come from the
Proton books.

---

## Installation

### Linux

#### Requirements

- **Linux** with a graphical session and a secret keyring
  (`org.freedesktop.secrets`: the GNOME keyring, active by default on Linux
  Mint, Ubuntu and most desktops). The service keeps the Proton sessions
  there.
- **systemd** for the background service.
- **Thunderbird**.
- Only to build the program yourself: **Go 1.27.5** or later
  ([go.dev/dl](https://go.dev/dl/); the `golang` package of most distributions
  is older), and the libraries of the graphical toolkit:

```
sudo apt install gcc pkg-config libgl1-mesa-dev xorg-dev libxkbcommon-dev \
  libwayland-dev wayland-protocols
```

#### Downloading

Each release carries the program built for Linux on x86-64 computers, with its
SHA-256 fingerprint:

```
url=https://github.com/lafontaj/carddav-for-proton/releases/latest/download
wget "$url/carddav-for-proton-linux-x64"
wget "$url/carddav-for-proton-linux-x64.sha256"
sha256sum -c carddav-for-proton-linux-x64.sha256
chmod +x carddav-for-proton-linux-x64
```

`sha256sum` must answer `OK`. The program is built by GitHub from the sources
of the release, on Ubuntu 22.04: it runs on Linux Mint 21, Ubuntu 22.04 and
later.

#### Building

Instead of downloading it, you can build the program:

```
git clone https://github.com/lafontaj/carddav-for-proton.git
cd carddav-for-proton
go build -o carddav-for-proton ./cmd/carddav-for-proton
```

#### Installing

Run the program you have just downloaded or built:

```
./carddav-for-proton-linux-x64
```

(or `./carddav-for-proton` for a program you built).

The window says that the program is not installed yet: click *Install this
version*, in the window's banner or in the *Settings* tab. The program is
copied to `~/.local/bin/carddav-for-proton`, the service is installed and
started, and the icon at login and the menu entry are put in place. The
*Settings* tab then turns each of these on or off:

- the service in the background, started by systemd;
- the icon in the system tray when the session opens;
- the entry in the menu (*Internet*);
- a shortcut on the desktop.

From then on, open the program from the menu or the shortcut. To update it,
download or build the new version, run it, and click *Install this version*
again: the service restarts on the new program. The downloaded file can then be
deleted.

#### Running before you sign in (linger)

By default, systemd starts the service when you sign in. To have it started
with the computer, turn on *linger* for your account, once, in a terminal:

```
sudo loginctl enable-linger $USER
```

The service then waits for your keyring, which is unlocked when you sign in.
The *Settings* tab says whether linger is on.

#### A second account on the same computer

Each account of the computer runs its own service, on its own port. The first
installation takes port 1085; the next account gets the next free port. The
port can be changed in *Settings › Port*; Thunderbird's books must then be
given the new location.

### Windows

#### Requirements

- **Windows 10 or 11**, on an x64 computer.
- **Thunderbird**.

The Windows programs are built on Linux, with MinGW-w64: see
`scripts/windows.sh`.

#### Downloading

Each release carries `carddav-for-proton-windows-x64.zip` and its SHA-256
fingerprint. In PowerShell, in the folder of the download:

```
(Get-FileHash carddav-for-proton-windows-x64.zip -Algorithm SHA256).Hash
Get-Content carddav-for-proton-windows-x64.zip.sha256
```

Both lines must begin with the same 64 characters, letter case aside.

#### Installing

Unzip the file (right-click, *Extract All…*). The `carddav-for-proton` folder
holds:

- `carddav-for-proton-window.exe`: the window and the icon in the
  notification area;
- `carddav-for-proton.exe`: the command line, with the same commands as on
  Linux;
- `mesa`: used only where Windows offers no OpenGL, see below;
- `LICENSE`.

Open `carddav-for-proton-window.exe` and click *Install this version*. The
program is installed for your account alone, without the rights of an
administrator: it is copied to `%LOCALAPPDATA%\Programs\carddav-for-proton`,
the service starts at once and at each sign-in, the icon appears in the
notification area at sign-in, and an entry is added to the Start menu. The
folder of the program is added to your `Path`, so that `carddav-for-proton`
works in any terminal opened afterwards. The *Settings* tab turns each of
these on or off; updating works as on Linux. Windows has no linger: the
service starts when you sign in. The extracted folder can then be deleted.

#### The warning of SmartScreen

The programs are not signed yet. Windows SmartScreen may then say *Windows
protected your PC*: once the fingerprint checked, click *More info*, then
*Run anyway*.

#### Virtual machines and remote desktop

The window draws itself with OpenGL 2.1 or later, which Windows offers only
with the driver of a graphics card. Where it offers none, as in most virtual
machines and over remote desktop, the window draws in software with Mesa, from
the `mesa` folder: it opens a little more slowly, and works the same. Without
that folder, a message says why the window cannot open. The service does not
need OpenGL.

### Uninstalling

In the *Settings* tab, *Uninstall…* stops the service and removes what the
installation put in place: the program, the service, the icon at sign-in, the
menu entry and the shortcut, and on Windows the folder of the programs in the
`Path`. On Windows the folder of the programs goes once the window has closed.
On Linux, linger, a setting of the account, is left as it is. The same is done
in a terminal by:

```
carddav-for-proton uninstall
```

Your Proton sessions, the settings and the trash are kept, so that installing
again finds them. To remove them too, tick *Also remove my data* in the
window, or add `--data` to the command, which asks you to confirm: each book
is signed out at Proton, and the settings, the index and the trash of this
computer are removed. The copies of deleted contacts kept in the trash are then
lost; the contacts themselves stay at Proton, untouched.

A new installation then starts afresh: the books are added again, and the
service gets a new password for Thunderbird. The address books Thunderbird
already has no longer connect, without saying so: they stay frozen as they
were. Remove them in Thunderbird and connect the books again, as in *Connecting
Thunderbird*.

---

## Use

### Adding a book

In the *Books* tab, click *Add a book…*:

1. give a **short name**: lower-case letters, digits and dashes, such as
   `personal`; it names the book in its address;
2. give the **name shown in Thunderbird**, such as `Proton personal`;
3. click *Open in the default browser*, or *Copy the address* to open it in
   another browser, another browser profile or on another device;
4. sign in on Proton's page. If Proton offers several accounts, choose the
   one this book is for.

The book is ready in Thunderbird within a few seconds. *Sign in again…*
renews a book's session with the same account; *Disconnect…* closes the
session at Proton and removes the book. Neither touches the contacts at
Proton.

### Connecting Thunderbird

In Thunderbird, open the address book and create a new address book. In the
window that opens, choose *Add Remote Address Book*:

1. enter the **user name** and, in the *URL/Hostname* field, the **location**
   given by the *Thunderbird* tab (by default `carddav` and
   `http://127.0.0.1:1085/`);
2. when Thunderbird asks for the password, paste the one copied with the
   *Copy* button of the *Password* line;
3. Thunderbird then offers the books of the service: tick those to add.

Older versions of Thunderbird, or a Thunderbird whose *Account Hub* is turned
off for address books, show instead *New Address Book › Add CardDAV Address
Book*, with the fields *Username* and *Location*: the values are the same.

The password only protects your books from the other accounts of the
computer; it is not your Proton password. The service only listens on the
computer itself, never on the network.

⚠ **Changing the password.** *Change the password…* replaces it at once, but
Thunderbird does not ask for the new one: it stops synchronising the books
without saying so. Give it the new password by hand:

1. copy it with the *Copy* button of the *Password* line;
2. in Thunderbird, open *Settings*, then *Privacy & Security*, then *Saved
   Passwords*;
3. find the entry `http://127.0.0.1:1085 (carddav-for-proton)`, user name
   `carddav`;
4. click in its password field, erase it and paste the new one.

The books of a service share this entry.

### Writing and the trash

A book is read-only until *Thunderbird may change, add and delete contacts*
is ticked in the *Books* tab. In a writable book, Thunderbird creates, changes
and deletes contacts at Proton.

Thunderbird remembers whether a book is read-only when it first finds it, and
never changes that by itself, not even after a synchronisation. Each change is
made in both places: after ticking writing in the program, untick *Read-only*
in the book's properties in Thunderbird; to go back to read-only, untick it in
the program and tick *Read-only* in Thunderbird.

Before a contact is deleted, the service keeps a copy of it in
`~/.local/share/carddav-for-proton/trash/<book>/`, one `.vcf` file per
contact. The *Trash* tab lists these copies, removes the ticked ones, empties
the trash, and removes the copies older than a number of days, once or
automatically (`0` keeps them until you remove them). **To restore a
contact**, import its copy into the book in Thunderbird: it goes back to
Proton.

### Languages

*Settings › Language* chooses the language of the window, of the service's
journal and of the commands. *Automatic* follows the language of the session.
The German, Spanish, Italian and Portuguese translations are machine
translations: corrections by native speakers are welcome.

### The command line

Every operation of the window also exists as a command:

```
carddav-for-proton
    open the window
carddav-for-proton --tray
    only show the icon in the system tray
carddav-for-proton login <book> ["Display name"]
    sign in through the browser
carddav-for-proton serve
    run the service
carddav-for-proton status
    ask the running service what it serves
carddav-for-proton info
    show the Thunderbird settings
carddav-for-proton write <book> on|off
    let Thunderbird change contacts, or not
carddav-for-proton trash list <book>
    show the copies of deleted contacts
carddav-for-proton trash remove <book> <n>...
    remove the copies numbered n
carddav-for-proton trash empty <book> [days]
    remove every copy, or those older than days
carddav-for-proton trash keep <days>
    remove copies after days (0: never)
carddav-for-proton password change
    replace the password Thunderbird uses
carddav-for-proton logout <book>
    sign out and forget the book
carddav-for-proton uninstall [--data]
    remove the program; with --data, your data too
carddav-for-proton version
    show the version of this program
```

### What Thunderbird does not say

- **A refused change is not shown.** When the service refuses a change, for
  example a deletion in a read-only book, Thunderbird shows the change at
  first, then the contact comes back at the next synchronisation.
- **A wrong password is not asked again.** Thunderbird stops synchronising
  without a message; see *Changing the password* above.

## The Android application

*Contacts Bridge for Proton* brings the same Proton contacts into the Contacts
application of an Android phone, with no server and no computer: the
application talks to Proton directly, as the Linux program does.

<p align="center"><img src="docs/images/android-main-en.png" alt="The application's screen" width="300"></p>

### What it does

- Each linked Proton account becomes an Android account, named after its
  address, whose contacts appear in the Contacts application.
- Android synchronises the account at regular intervals (every hour by
  default, from 15 minutes to 12 hours) and a few seconds after a change made
  on the phone. *Synchronise now* starts a synchronisation at once.
- A contact created, changed or deleted in Contacts is sent to Proton. Only
  the contacts whose version changed are downloaded again.
- The dot before the account is green when the last synchronisation went
  through, red when it failed.
- The screen, the notifications and the application's name follow the
  phone's language, or the one chosen for the application alone in Android's
  settings (Android 13 and later).

### Installing on the phone

It needs Android 8 or later, on a 64-bit ARM phone (nearly every phone in use
today). On the phone, download `carddav-for-proton-android.apk` from the
[latest release](https://github.com/lafontaj/carddav-for-proton/releases/latest)
and open it; Android asks to allow installing from the browser.

The application is signed by a key whose certificate has the SHA-256
fingerprint:

```
56:6C:F0:33:4C:87:29:91:DC:31:09:1A:77:73:B0:E5:CE:61:16:83:2D:1D:59:4C:E0:D8:19:22:A5:A8:70:7D
```

Each new version installs over the previous one, keeping the accounts and the
settings.

### First sign-in

*Sign in to Proton* first asks for access to the contacts and for leave to
show notifications, then opens Proton's page in the browser. Sign in and come
back to the application: the account is added and its first synchronisation
starts. A second account is added the same way with *Add a Proton account*.
In Google's Contacts application, the account appears among the accounts to
show.

### Changes, deletions and the trash

The Contacts editor offers the fields the application carries to Proton:
name, nickname, phones, e-mail addresses, postal addresses, company and
title, note, birthday, web sites, and the photo. Everything the phone does
not show (groups, the keys and encryption settings of an address) stays at
Proton as it is: only the fields that changed are written again.

A photo set on the phone is sent to Proton made as small as the photos of
Proton's web client, with a short side of 180 pixels. A photo is sent only
when it was changed on the phone: Android compresses again every image it
keeps, and sending back the copy it holds would wear the photo a little more
at every synchronisation.

Before a contact is deleted at Proton, the application keeps a copy of it in
the account's **trash**. When a contact was changed both on the phone and at
Proton, Proton's version is kept and the phone's goes to the trash. *Restore*
creates the contact again at Proton; copies are kept 90 days by default, a
delay that can be set.

<p align="center"><img src="docs/images/android-trash-en.png" alt="Trash" width="300"></p>

A synchronisation that would delete more than 10 contacts at Proton at once
(a number that can be set) deletes nothing: it waits until you confirm the
deletions or put the contacts back.

### Notifications

The application only notifies what asks you to act or to know: deletions
waiting for an answer (with *Confirm* and *Put the contacts back* in the
notification), a contact changed on both sides, a contact Proton refused, a
session to renew, a failed synchronisation, and Proton unreachable for more
than two hours.

A phone left resting takes the network from applications in the background,
and its contacts service may refuse a write for a while. Neither is worth an
alarm: Android tries again later. Such a failure only shows on the account's
line in the application; the notification comes if the phone has network and
Proton still cannot be reached, or if the contacts service keeps refusing, for
two hours.

A contact Proton refuses, such as one whose e-mail address has a name before
it, does not stop the synchronisation: it stays as it is on the phone, the
screen and a notification name it with Proton's reason, and it is sent again
once corrected. Each kind can
be turned off on its own in Android's notification settings.

<p align="center"><img src="docs/images/android-notification-en.png" alt="Notification of deletions waiting" width="450"></p>

### What to know

- Android waits about thirty seconds after a change before sending it, so as
  to send at once the changes made one after the other.
- A phonetic name or a group set on the phone is not sent to Proton.
- The Contacts application crops the photo it is given to a square: a photo
  set on the phone reaches Proton as a square.
- Removing the account, in the application or in Android's settings, removes
  its contacts from the phone; nothing is deleted at Proton.

## Code signing policy

The Android application is signed with the project's own key. The SHA-256
fingerprint of its certificate is given in *Installing on the phone* and in
the notes of each release; Android refuses an update signed by another key.

The Windows programs are not signed. What vouches for them is how they are
made: every file of a release is built by the release workflow of this
repository, on GitHub's servers, from the public sources of a tag, and the log
of that build stays readable under *Actions*. Each file is published with its
SHA-256 checksum, to compare with the file you downloaded, as shown in
*Downloading*. The files of Mesa added to the Windows zip are those of
[mesa-dist-win](https://github.com/pal1000/mesa-dist-win), as published there;
the workflow checks their archive against the SHA-256 written in it.

**Privacy.** This program will not transfer any information to other
networked systems unless specifically requested by the user or the person
installing or operating it. It talks only to Proton, to read and write the
contacts of the accounts the user signs in to, and to Thunderbird on the same
computer.

---

# Part 2 — Technical guide

This part describes how things work inside. It is not needed to use the
program.

## Architecture

```
core/        reading and writing Proton contacts: cards, keys, encryption
service/     the CardDAV server: books, index, ETags, trash on deletion
engine/      every operation: settings, sessions, sign-in, the running service
control/     the service's control socket: JSON over HTTP, and its client
weblogin/    signing in through the browser (session fork)
i18n/        translations: gettext catalogs built into the program
version/     version, commit and fingerprint of the running program
ui/          the window and the tray icon (Fyne)
cmd/carddav-for-proton/   the program: window, service, commands, installer
cmd/extract-strings/      builds the translation template from the code
cmd/demo-screens/         takes the screenshots of this document
```

`core`, `service` and `engine` depend on no graphical toolkit and no part of
Linux beyond the keyring they are given: they are meant to be reused as they
are by another front end. Only `ui` and `cmd/carddav-for-proton` belong to
Linux.

## The contacts at Proton

Proton keeps each contact as several cards:

- a **signed card in clear text**: the name (`FN`), the `UID` and the e-mail
  addresses;
- an **encrypted and signed card**: everything else (telephones, addresses,
  notes…);
- a **clear card**: the groups (`CATEGORIES`).

The service checks the signatures, decrypts, and gives Thunderbird one vCard.
On writing, it splits the vCard the same way, signs and encrypts it with the
account's keys, and sends the cards to Proton. A contact's file is named after
its `UID`; its ETag comes from the modification time and size Proton gives it.

To answer quickly, each book keeps an **index** of its contacts, saved in
`~/.cache/carddav-for-proton/` so that it is not rebuilt at each start.

## Sign-in and sessions

Signing in uses Proton's *session fork*: the browser, where you sign in, hands
a session to the program. The program identifies itself to Proton as a
third-party client. Each book has its own session, kept in the keyring with
the key password it needs; the service resumes it at start-up and renews it
as Proton requires.

## Where things are kept

| What | Where |
|---|---|
| Settings (books, port, trash delay, language), no secret | `~/.config/carddav-for-proton/config.json` |
| Proton sessions and the local password | the keyring (Secret Service) |
| Index of each book | `~/.cache/carddav-for-proton/` |
| Copies of deleted contacts | `~/.local/share/carddav-for-proton/trash/` |
| Control socket of the service | `/tmp/carddav-for-proton-<uid>/control.sock`, in a folder only this account can open |
| The program | `~/.local/bin/carddav-for-proton` |
| The service | `~/.config/systemd/user/carddav-for-proton.service` |
| Icon at login, menu entry | `~/.config/autostart/` and `~/.local/share/applications/`, file `carddav-for-proton.desktop` |

On Windows:

| What | Where |
|---|---|
| Settings, no secret | `%APPDATA%\carddav-for-proton\config.json` |
| Proton sessions and the local password | the Credential Manager |
| Index of each book | `%LOCALAPPDATA%\carddav-for-proton\cache\` |
| Copies of deleted contacts | `%LOCALAPPDATA%\carddav-for-proton\trash\` |
| Control socket of the service | `%LOCALAPPDATA%\carddav-for-proton\control.sock` |
| The programs and Mesa | `%LOCALAPPDATA%\Programs\carddav-for-proton\` |
| Service and icon at sign-in | the values `carddav-for-proton-service` and `carddav-for-proton` of `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` |
| Start menu entry, desktop shortcut | `Proton contacts for Thunderbird.lnk` |

The service listens on `127.0.0.1` only. The settings file is rewritten by the
program; it never needs editing by hand.

## The running service

- **Settings applied live.** The service watches its settings file: a book
  added, removed, made writable or signed in again is taken into account
  within seconds, without a restart.
- **Waiting for the keyring.** Started before the session opens, the service
  asks the keyring again every 30 seconds until it is unlocked.
- **One book does not hold the others.** Each book opens its session on its
  own, in 90 seconds at most, and is served as soon as it is open. A book that
  could not be opened is tried again every 5 minutes.
- **Network changes.** Requests to Proton have time limits, and idle
  connections are checked, so that a connection cut by a VPN that reconnects
  is replaced instead of hanging.

## Versions

`carddav-for-proton version`, and the *State* tab for the window, the service
and the installed program, give:

```
0.1.0 (6777eaa, 2026-12-18, modified) · 621d1d71
```

the version number, the commit, its date, `modified` when the program was
built from a working copy with changes, and the first characters of the
SHA-256 of the program file. Two programs with the same fingerprint are the
same file.

## Translations

The texts of the program are written in English and translated with gettext
catalogs, built into the program: `i18n/locale/<language>.po`. After changing
a text in the code:

```
go run ./cmd/extract-strings > i18n/locale/carddav-for-proton.pot
msgmerge --update --no-location i18n/locale/fr.po i18n/locale/carddav-for-proton.pot
```

then the same `msgmerge` for each catalog, and translate what is new. The
tests fail as long as the template does not match the code or a catalog is
incomplete, holds a fuzzy entry, or changes a placeholder or the number of
lines of a text.

## Tests

```
go test ./...
```

The tests replace Proton with a fake that applies Proton's rules for cards,
signatures and encryption.

## The screenshots of this document

```
scripts/screenshots.sh
```

runs the real window and the real service with made-up contacts, in a
namespace of their own where `/home/myuser` exists and the port is free, then
photographs each tab in English and French into `docs/images/`. The real home
and the running service are not touched. It needs `xvfb-run`, ImageMagick,
`unshare` and `ip`.

## How the Android application works

```
mobile/      the Go core for Android, bound by gomobile: accounts, synchronisation, trash
cardfields/  a vCard as the fields of a phone's address book, and back
android/     the application: Android account, sync adapter, screens
```

The application reuses `core`, `engine` and `weblogin` unchanged: gomobile
binds them into a library that the Kotlin code calls. The Kotlin code uses
only Android's own libraries, with no outside dependency.

**Synchronisation** goes through Android's sync adapter, which grants the
network while it runs. Each contact on the phone keeps its Proton identifier
and its version. A pass first sends the phone's changes, then brings in
Proton's.

**Merging** is done kind by kind (`cardfields.Apply`): the card Proton holds
is read again, and only the kinds of fields the phone changed are written
again. An e-mail address that is kept keeps its group, and so the keys and
settings Proton ties to it.

**Photos** travel in the encrypted card, as an image in the card itself.
Android compresses again every photo it is given, so the photo read back
never matches the one written: each contact keeps the tag of the photo Proton
holds and the tag of the photo as the phone stored it, and a photo is sent
only when the one on the phone no longer matches the second tag. A contact
written by an older version of the application is brought in again once, to
receive its photo.

**Sessions** are encrypted with a key of the Android keystore, which never
leaves the phone; Android's backups leave them out. An account opens with the
stored tokens, renewed only when Proton asks, and the operations on one
account run one after the other: two renewals of the same session at once
make Proton close it.

**Building:**

```
scripts/android.sh            # a test APK, signed with the debug key
scripts/android.sh release    # the published APK, signed with the release key
```

It needs Go, gomobile, the Android SDK with its NDK, Gradle and a JDK 17 or
later. The application's version is the one in `version/version.go`. The
release workflow builds and signs the APK on GitHub; the key is kept there
only in the repository's secrets. A check run at every build makes sure each
language has every text, with the same placeholders.

The application's screenshots are taken on a phone, with a test account and
made-up contacts, then anonymised.

## How the Windows program works

The Windows program is the Linux program's code; what differs is in the files
`*_windows.go` of `cmd/carddav-for-proton` and in `i18n/system_windows.go`.

- **Two programs.** A Windows program is either a console program or a
  windowed one. `carddav-for-proton.exe` is built for the console and gives the
  commands; `carddav-for-proton-window.exe`, built from the same code, opens no
  console and runs the window. The service installed for sign-in is the
  windowed program started with `serve`, so that no console opens.
- **Language.** With no variable of the environment to name it, the language
  is the first display language of Windows' settings that the program speaks.
- **OpenGL and Mesa.** Windows loads `opengl32.dll` before the program starts:
  from the program's folder if it holds one, from the system's otherwise. Mesa
  cannot be chosen once the program runs, and it must not sit next to it,
  where it would replace the driver of every graphics card. The window
  therefore asks the system's OpenGL for its version; below 2.1, it places in
  the `mesa` folder a hard link to its own file (a copy where links are
  refused), starts it from there with `GALLIUM_DRIVER=llvmpipe`, and steps
  aside. Mesa's other way, through DirectX 12, fails in virtual machines.
- **Stopping and updating.** Windows has no systemd: the window asks the
  service to stop through the control channel. Windows refuses to write over a
  program that runs, but lets it be renamed: installation sets the running
  file aside as `.old`, puts the new one in place, restarts the service, and
  removes the old file at the next installation.
- **Building.** `scripts/windows.sh` builds both programs on Linux with
  MinGW-w64, with the icon, the version and the manifest of
  `cmd/carddav-for-proton/winres`. The release adds Mesa from `mesa-dist-win`,
  whose version and SHA-256 it pins, with the licences of Mesa and LLVM in
  `mesa\LICENSES.txt`; the tests also run on Windows.

## Licence

MIT; see [LICENSE](LICENSE).
