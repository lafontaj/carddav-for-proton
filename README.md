🇬🇧 English | 🇫🇷 [Français](README_fr.md)

# Proton contacts in Thunderbird (Linux)

**carddav-for-proton** shows the contacts of one or more Proton accounts in
Thunderbird's address book, and lets Thunderbird change them. It is a small
CardDAV service that runs on your own computer: Thunderbird talks to it as to
any CardDAV server, and the service reads and writes the contacts at Proton,
encrypted as Proton keeps them.

Proton Mail Bridge already brings the mail to Thunderbird, but not the
contacts. This program fills that gap.

> **To start the program:** run `carddav-for-proton` with no argument.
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

### Requirements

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

### Downloading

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

### Building

Instead of downloading it, you can build the program:

```
git clone https://github.com/lafontaj/carddav-for-proton.git
cd carddav-for-proton
go build -o carddav-for-proton ./cmd/carddav-for-proton
```

### Installing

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

### Running before you sign in (linger)

By default, systemd starts the service when you sign in. To have it started
with the computer, turn on *linger* for your account, once, in a terminal:

```
sudo loginctl enable-linger $USER
```

The service then waits for your keyring, which is unlocked when you sign in.
The *Settings* tab says whether linger is on.

### A second account on the same computer

Each account of the computer runs its own service, on its own port. The first
installation takes port 1085; the next account gets the next free port. The
port can be changed in *Settings › Port*; Thunderbird's books must then be
given the new location.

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
carddav-for-proton version
    show the version of this program
```

### What Thunderbird does not say

- **A refused change is not shown.** When the service refuses a change, for
  example a deletion in a read-only book, Thunderbird shows the change at
  first, then the contact comes back at the next synchronisation.
- **A wrong password is not asked again.** Thunderbird stops synchronising
  without a message; see *Changing the password* above.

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

## Licence

MIT; see [LICENSE](LICENSE).
