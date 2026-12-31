🇬🇧 [English](README.md) | 🇫🇷 Français

# Les contacts Proton dans Thunderbird et sur Android

**carddav-for-proton** affiche les contacts d'un ou de plusieurs comptes Proton
dans le carnet d'adresses de Thunderbird, et permet à Thunderbird de les
modifier. C'est un petit service CardDAV qui tourne sur votre propre
ordinateur, sous Linux ou Windows : Thunderbird lui parle comme à n'importe
quel serveur CardDAV, et le service lit et écrit les contacts chez Proton,
chiffrés comme Proton les garde.

Proton Mail Bridge amène déjà le courriel dans Thunderbird, mais pas les
contacts. Ce programme comble ce manque.

Une application Android, *Pont de contacts pour Proton*, amène les mêmes
contacts dans l'application Contacts d'un téléphone, et y permet aussi de les
modifier : voir [l'application Android](#lapplication-android).

> **Pour démarrer le programme :** lancez `carddav-for-proton` sans argument ;
> sous Windows, ouvrez `carddav-for-proton-window.exe`.
>
> Il ouvre une fenêtre d'où tout se fait : installer le programme et son
> service, se connecter à Proton, brancher Thunderbird, la corbeille des
> contacts supprimés, la langue. La ligne de commande fait les mêmes choses
> pour qui la préfère.

Ce projet est indépendant. Il n'est ni fait, ni approuvé, ni soutenu par
Proton AG.

Ce document a deux parties. La première dit ce que fait le programme, comment
l'installer et comment s'en servir. La seconde, le [guide technique](#partie-2--guide-technique),
décrit son fonctionnement interne.

---

# Partie 1 — Présentation

## Captures d'écran

L'onglet *Carnets* : une section par compte Proton. Chaque carnet indique le
compte qu'il montre, le nombre de contacts qu'il sert, et si Thunderbird peut
le modifier.

![Carnets](docs/images/books-fr.png)

L'onglet *Thunderbird* donne ce que Thunderbird demande quand on ajoute les
carnets : le nom d'utilisateur, l'adresse et le mot de passe, chacun avec son
bouton *Copier*.

![Thunderbird](docs/images/thunderbird-fr.png)

L'onglet *Corbeille* : une copie de chaque contact supprimé depuis Thunderbird
y est gardée, et peut être rétablie en l'important.

![Corbeille](docs/images/trash-fr.png)

L'onglet *État* : si le service tourne, la version de chaque partie, et les
dernières lignes du journal du service. Les requêtes de Thunderbird n'y
figurent pas, sauf si *Afficher les requêtes de Thunderbird* est coché.

![État](docs/images/state-fr.png)

L'onglet *Réglages* : la langue, l'installation, le service et son démarrage
avant l'ouverture de la session, l'entrée du menu, l'icône, le port.

![Réglages](docs/images/settings-fr.png)

## Ce que fait le programme

- **Les contacts Proton dans Thunderbird.** Chaque compte Proton devient un
  carnet d'adresses dans Thunderbird, tenu à jour dans les deux sens : un
  contact ajouté ou modifié sur le site de Proton ou sur un téléphone paraît
  dans Thunderbird, et l'inverse.
- **Plusieurs comptes.** Une personne peut afficher plusieurs comptes Proton,
  chacun dans son carnet. Plusieurs personnes qui partagent l'ordinateur ont
  chacune leur service, sur leur port, avec leurs propres connexions.
- **La lecture d'abord.** Un nouveau carnet est en lecture seule. L'écriture
  s'active carnet par carnet, d'une case à cocher.
- **Une corbeille pour les suppressions.** Quand Thunderbird supprime un
  contact, le service en garde d'abord une copie sur l'ordinateur. Les copies
  sont retirées après le nombre de jours que vous choisissez, ou gardées
  jusqu'à ce que vous les retiriez.
- **La connexion par le navigateur.** Le programme ne voit jamais votre mot
  de passe Proton : vous vous connectez sur la page de Proton elle-même, dans
  le navigateur de votre choix, même dans un autre profil de navigateur ou
  sur un autre appareil.
- **Un service en arrière-plan.** Le service démarre avec votre session, ou
  avec l'ordinateur si vous le permettez, et attend que votre trousseau soit
  déverrouillé. Il supporte les changements de réseau, comme un VPN qui se
  reconnecte, et retente un carnet qu'il n'a pas pu ouvrir.
- **Une fenêtre et une icône.** Tout se règle depuis la fenêtre ; une icône
  dans la barre des tâches l'ouvre. Chaque réglage a son champ ou sa case :
  rien n'exige de modifier un fichier à la main.
- **Six langues** : anglais, français, allemand, espagnol, italien et
  portugais.

**Ce qu'il ne fait pas.** Thunderbird ne garde ses listes de diffusion que
dans ses carnets locaux, jamais dans un carnet CardDAV. Les listes restent donc
dans un carnet local de Thunderbird ; les contacts qu'elles contiennent
peuvent venir des carnets Proton.

---

## Installation

### Linux

#### Prérequis

- **Linux** avec une session graphique et un trousseau de secrets
  (`org.freedesktop.secrets` : le trousseau GNOME, actif par défaut sous Linux
  Mint, Ubuntu et la plupart des bureaux). Le service y garde les sessions
  Proton.
- **systemd** pour le service en arrière-plan.
- **Thunderbird**.
- Seulement pour construire le programme vous-même : **Go 1.27.5** ou plus
  récent
  ([go.dev/dl](https://go.dev/dl/) ; le paquet `golang` de la plupart des
  distributions est plus ancien), et les bibliothèques de la boîte à outils
  graphique :

```
sudo apt install gcc pkg-config libgl1-mesa-dev xorg-dev libxkbcommon-dev \
  libwayland-dev wayland-protocols
```

#### Téléchargement

Chaque version publiée porte le programme construit pour Linux sur les
ordinateurs x86-64, avec son empreinte SHA-256 :

```
url=https://github.com/lafontaj/carddav-for-proton/releases/latest/download
wget "$url/carddav-for-proton-linux-x64"
wget "$url/carddav-for-proton-linux-x64.sha256"
sha256sum -c carddav-for-proton-linux-x64.sha256
chmod +x carddav-for-proton-linux-x64
```

`sha256sum` doit répondre `OK`. Le programme est construit par GitHub à partir
des sources de la version, sous Ubuntu 22.04 : il fonctionne sous Linux Mint 21,
Ubuntu 22.04 et plus récents.

#### Construction

Au lieu de le télécharger, vous pouvez construire le programme :

```
git clone https://github.com/lafontaj/carddav-for-proton.git
cd carddav-for-proton
go build -o carddav-for-proton ./cmd/carddav-for-proton
```

#### Installation du programme

Lancez le programme que vous venez de télécharger ou de construire :

```
./carddav-for-proton-linux-x64
```

(ou `./carddav-for-proton` pour un programme que vous avez construit).

La fenêtre indique que le programme n'est pas encore installé : cliquez sur
*Installer cette version*, dans le bandeau de la fenêtre ou dans l'onglet
*Réglages*. Le programme est copié dans `~/.local/bin/carddav-for-proton`, le
service est installé et démarré, et l'icône à l'ouverture de session et
l'entrée du menu sont mises en place. L'onglet *Réglages* active ou désactive
ensuite chacun d'eux :

- le service en arrière-plan, lancé par systemd ;
- l'icône dans la barre des tâches à l'ouverture de la session ;
- l'entrée dans le menu (*Internet*) ;
- un raccourci sur le bureau.

Ensuite, ouvrez le programme par le menu ou le raccourci. Pour le mettre à
jour, téléchargez ou construisez la nouvelle version, lancez-la, et cliquez de
nouveau sur *Installer cette version* : le service redémarre sur le nouveau
programme. Le fichier téléchargé peut ensuite être supprimé.

#### Démarrer avant l'ouverture de la session (linger)

Par défaut, systemd démarre le service à l'ouverture de votre session. Pour
qu'il démarre avec l'ordinateur, activez le *linger* de votre compte, une fois,
dans un terminal :

```
sudo loginctl enable-linger $USER
```

Le service attend alors votre trousseau, qui se déverrouille à l'ouverture de
votre session. L'onglet *Réglages* indique si le linger est activé.

#### Un deuxième compte sur le même ordinateur

Chaque compte de l'ordinateur a son propre service, sur son propre port. La
première installation prend le port 1085 ; le compte suivant obtient le
premier port libre après lui. Le port se change dans *Réglages › Port* ; il
faut ensuite donner la nouvelle adresse aux carnets de Thunderbird.

### Windows

#### Prérequis

- **Windows 10 ou 11**, sur un ordinateur x64.
- **Thunderbird**.

Les programmes Windows sont compilés sous Linux, avec MinGW-w64 : voir
`scripts/windows.sh`.

#### Téléchargement

Chaque version publiée porte `carddav-for-proton-windows-x64.zip` et son
empreinte SHA-256. Dans PowerShell, dans le dossier du téléchargement :

```
(Get-FileHash carddav-for-proton-windows-x64.zip -Algorithm SHA256).Hash
Get-Content carddav-for-proton-windows-x64.zip.sha256
```

Les deux lignes doivent commencer par les mêmes 64 caractères, majuscules et
minuscules mises à part.

#### Installation du programme

Décompressez le fichier (clic droit, *Extraire tout…*). Le dossier
`carddav-for-proton` contient :

- `carddav-for-proton-window.exe` : la fenêtre et l'icône de la zone de
  notification ;
- `carddav-for-proton.exe` : la ligne de commande, avec les mêmes commandes
  que sous Linux ;
- `mesa` : utilisé seulement là où Windows n'offre pas OpenGL, voir plus bas ;
- `LICENSE`.

Ouvrez `carddav-for-proton-window.exe` et cliquez sur *Installer cette
version*. Le programme est installé pour votre compte seul, sans droits
d'administrateur : il est copié dans
`%LOCALAPPDATA%\Programs\carddav-for-proton`, le service démarre aussitôt et à
chaque ouverture de session, l'icône apparaît dans la zone de notification à
l'ouverture de session, et une entrée s'ajoute au menu Démarrer. Le dossier du
programme est ajouté à votre `Path`, pour que `carddav-for-proton` fonctionne
dans tout terminal ouvert ensuite. L'onglet *Réglages* active ou désactive
chacun de ces éléments ; la mise à jour se fait comme sous Linux. Windows n'a
pas de linger : le service démarre à l'ouverture de votre session. Le dossier
décompressé peut ensuite être supprimé.

#### L'avertissement de SmartScreen

Les programmes ne sont pas encore signés. Windows SmartScreen peut alors
afficher *Windows a protégé votre ordinateur* : une fois l'empreinte vérifiée,
cliquez sur *Informations complémentaires*, puis sur *Exécuter quand même*.

#### Machines virtuelles et bureau à distance

La fenêtre se dessine avec OpenGL 2.1 au moins, que Windows n'offre qu'avec le
pilote d'une carte graphique. Là où il n'en offre pas, comme dans la plupart
des machines virtuelles et par bureau à distance, la fenêtre se dessine en
logiciel avec Mesa, depuis le dossier `mesa` : elle s'ouvre un peu plus
lentement, et fonctionne de la même façon. Sans ce dossier, un message
explique pourquoi la fenêtre ne peut pas s'ouvrir. Le service n'a pas besoin
d'OpenGL.

### Désinstallation

Dans l'onglet *Réglages*, *Désinstaller…* arrête le service et retire ce que
l'installation a mis en place : le programme, le service, l'icône à
l'ouverture de session, l'entrée du menu et le raccourci, et sous Windows le
dossier des programmes dans le `Path`. Sous Windows, le dossier des programmes
disparaît une fois la fenêtre fermée. Sous Linux, le linger, un réglage du
compte, reste tel quel. La même chose se fait dans un terminal par :

```
carddav-for-proton uninstall
```

Vos sessions Proton, les réglages et la corbeille sont gardés, pour qu'une
nouvelle installation les retrouve. Pour les supprimer aussi, cochez
*Supprimer aussi mes données* dans la fenêtre, ou ajoutez `--data` à la
commande, qui demande de confirmer : chaque carnet est déconnecté chez Proton,
et les réglages, l'index et la corbeille de cet ordinateur sont supprimés. Les
copies des contacts supprimés gardées dans la corbeille sont alors perdues ;
les contacts eux-mêmes restent chez Proton, intacts.

Une nouvelle installation repart alors de zéro : les carnets s'ajoutent de
nouveau, et le service crée un nouveau mot de passe pour Thunderbird. Les
carnets d'adresses que Thunderbird a déjà ne se connectent plus, sans le
signaler : ils restent figés tels quels. Supprimez-les dans Thunderbird et
branchez de nouveau les carnets, comme dans *Brancher Thunderbird*.

---

## Utilisation

### Ajouter un carnet

Dans l'onglet *Carnets*, cliquez sur *Ajouter un carnet…* :

1. donnez un **nom court** : lettres minuscules, chiffres et tirets, comme
   `personnel` ; il nomme le carnet dans son adresse ;
2. donnez le **nom affiché dans Thunderbird**, comme `Proton personnel` ;
3. cliquez sur *Ouvrir dans le navigateur par défaut*, ou sur *Copier
   l'adresse* pour l'ouvrir dans un autre navigateur, un autre profil de
   navigateur ou sur un autre appareil ;
4. connectez-vous sur la page de Proton. Si Proton propose plusieurs comptes,
   choisissez celui auquel ce carnet est destiné.

Le carnet est prêt dans Thunderbird en quelques secondes. *Se reconnecter…*
renouvelle la session d'un carnet avec le même compte ; *Déconnecter…* ferme la
session chez Proton et retire le carnet. Ni l'un ni l'autre ne touche aux
contacts chez Proton.

### Brancher Thunderbird

Dans Thunderbird, ouvrez le carnet d'adresses et créez un nouveau carnet
d'adresses. Dans la fenêtre qui s'ouvre, choisissez *Ajouter un carnet
d'adresses distant* :

1. saisissez le **nom d'utilisateur** et, dans le champ *URL/nom d'hôte*,
   l'**adresse** donnés par l'onglet *Thunderbird* (par défaut `carddav` et
   `http://127.0.0.1:1085/`) ;
2. quand Thunderbird demande le mot de passe, collez celui copié avec le
   bouton *Copier* de la ligne *Mot de passe* ;
3. Thunderbird propose alors les carnets du service : cochez ceux à ajouter.

Les versions plus anciennes de Thunderbird, ou un Thunderbird dont le *Centre
de compte* est désactivé pour les carnets d'adresses, montrent à la place
*Nouveau carnet d'adresses › Ajouter un carnet d'adresses CardDAV*, avec les
champs *Nom d'utilisateur* et *Adresse* : les valeurs sont les mêmes.

Le mot de passe protège seulement vos carnets des autres comptes de
l'ordinateur ; ce n'est pas votre mot de passe Proton. Le service n'écoute que
sur l'ordinateur lui-même, jamais sur le réseau.

⚠ **Changer le mot de passe.** *Changer le mot de passe…* le remplace aussitôt,
mais Thunderbird ne demande pas le nouveau : il cesse de synchroniser les
carnets sans rien dire. Donnez-lui le nouveau mot de passe à la main :

1. copiez-le avec le bouton *Copier* de la ligne *Mot de passe* ;
2. dans Thunderbird, ouvrez *Paramètres*, puis *Vie privée et sécurité*, puis
   *Mots de passe enregistrés* ;
3. trouvez l'entrée `http://127.0.0.1:1085 (carddav-for-proton)`, utilisateur
   `carddav` ;
4. cliquez dans son champ de mot de passe, effacez-le et collez le nouveau.

Les carnets d'un même service partagent cette entrée.

### L'écriture et la corbeille

Un carnet est en lecture seule tant que *Thunderbird peut modifier, ajouter et
supprimer des contacts* n'est pas coché dans l'onglet *Carnets*. Dans un carnet
modifiable, Thunderbird crée, modifie et supprime des contacts chez Proton.

Thunderbird mémorise l'état « en lecture seule » d'un carnet quand il le
découvre, et ne le change plus de lui-même, même après une synchronisation.
Chaque changement se fait donc aux deux endroits : après avoir coché l'écriture
dans le programme, décochez *En lecture seule* dans les propriétés du carnet,
dans Thunderbird ; pour revenir à la lecture seule, décochez-la dans le
programme et cochez *En lecture seule* dans Thunderbird.

Avant qu'un contact soit supprimé, le service en garde une copie dans
`~/.local/share/carddav-for-proton/trash/<carnet>/`, un fichier `.vcf` par
contact. L'onglet *Corbeille* liste ces copies, retire celles qui sont cochées,
vide la corbeille, et retire les copies de plus d'un nombre de jours, une fois
ou automatiquement (`0` les garde jusqu'à ce que vous les retiriez). **Pour
rétablir un contact**, importez sa copie dans le carnet depuis Thunderbird :
il retourne chez Proton.

### Les langues

*Réglages › Langue* choisit la langue de la fenêtre, du journal du service et
des commandes. *Automatique* suit la langue de la session. Les traductions
allemande, espagnole, italienne et portugaise sont des traductions
automatiques : les corrections de locuteurs natifs sont bienvenues.

### La ligne de commande

Chaque opération de la fenêtre existe aussi en commande :

```
carddav-for-proton
    ouvrir la fenêtre
carddav-for-proton --tray
    afficher seulement l'icône dans la barre des tâches
carddav-for-proton login <carnet> ["Nom affiché"]
    se connecter par le navigateur
carddav-for-proton serve
    faire tourner le service
carddav-for-proton status
    demander au service ce qu'il sert
carddav-for-proton info
    afficher les réglages pour Thunderbird
carddav-for-proton write <carnet> on|off
    permettre ou non à Thunderbird de modifier
carddav-for-proton trash list <carnet>
    afficher les copies des contacts supprimés
carddav-for-proton trash remove <carnet> <n>...
    retirer les copies numérotées n
carddav-for-proton trash empty <carnet> [jours]
    retirer toutes les copies, ou celles de plus de jours
carddav-for-proton trash keep <jours>
    retirer les copies après jours (0 : jamais)
carddav-for-proton password change
    remplacer le mot de passe de Thunderbird
carddav-for-proton logout <carnet>
    se déconnecter et oublier le carnet
carddav-for-proton uninstall [--data]
    désinstaller le programme; avec --data, vos données aussi
carddav-for-proton version
    afficher la version de ce programme
```

### Ce que Thunderbird ne dit pas

- **Un changement refusé n'est pas signalé.** Quand le service refuse un
  changement, par exemple une suppression dans un carnet en lecture seule,
  Thunderbird montre d'abord le changement, puis le contact revient à la
  synchronisation suivante.
- **Un mot de passe faux n'est pas redemandé.** Thunderbird cesse de
  synchroniser sans message ; voir *Changer le mot de passe* plus haut.

## L'application Android

*Pont de contacts pour Proton* amène les mêmes contacts Proton dans
l'application Contacts d'un téléphone Android, sans serveur ni ordinateur :
l'application parle directement à Proton, comme le programme Linux.

<p align="center"><img src="docs/images/android-main-fr.png" alt="Écran de l'application" width="300"></p>

### Ce qu'elle fait

- Chaque compte Proton relié devient un compte Android, nommé par son adresse,
  dont les contacts paraissent dans l'application Contacts.
- Android synchronise le compte à intervalle régulier (toutes les heures par
  défaut, de 15 minutes à 12 heures) et quelques secondes après une
  modification faite sur le téléphone. *Synchroniser maintenant* lance une
  synchronisation tout de suite.
- Un contact créé, modifié ou supprimé dans Contacts est envoyé à Proton. Seuls
  les contacts dont la version a changé sont téléchargés de nouveau.
- La pastille devant le compte est verte quand la dernière synchronisation a
  réussi, rouge quand elle a échoué.
- L'écran, les notifications et le nom de l'application suivent la langue du
  téléphone, ou celle choisie pour l'application seule dans les réglages
  d'Android (Android 13 et plus récent).

### Installation sur le téléphone

Il faut Android 8 ou plus récent, sur un téléphone ARM 64 bits (la quasi-totalité
des téléphones actuels). Sur le téléphone, téléchargez
`carddav-for-proton-android.apk` depuis la
[dernière version publiée](https://github.com/lafontaj/carddav-for-proton/releases/latest)
et ouvrez-le ; Android demande d'autoriser l'installation depuis le navigateur.

L'application est signée par une clé dont le certificat a l'empreinte SHA-256 :

```
56:6C:F0:33:4C:87:29:91:DC:31:09:1A:77:73:B0:E5:CE:61:16:83:2D:1D:59:4C:E0:D8:19:22:A5:A8:70:7D
```

Chaque nouvelle version s'installe par-dessus la précédente, sans perdre les
comptes ni les réglages.

### Première connexion

*Se connecter à Proton* demande d'abord l'accès aux contacts et l'autorisation
d'afficher des notifications, puis ouvre la page de Proton dans le navigateur.
Connectez-vous et revenez à l'application : le compte s'ajoute et sa première
synchronisation commence. Un deuxième compte s'ajoute de la même façon avec
*Ajouter un compte Proton*. Dans l'application Contacts de Google, le compte
apparaît dans le choix des comptes affichés.

### Modifications, suppressions et corbeille

L'éditeur de Contacts propose les champs que l'application transmet à Proton :
nom, surnom, téléphones, courriels, adresses, entreprise et titre, note,
anniversaire, sites web, et la photo. Tout ce que le téléphone n'affiche pas
(groupes, clés et réglages de chiffrement d'une adresse) reste chez Proton tel
quel : seuls les champs modifiés sont réécrits.

Une photo choisie sur le téléphone est envoyée à Proton réduite comme celles du
client web de Proton, à 180 pixels sur le petit côté. Une photo n'est envoyée
que si elle a été changée sur le téléphone : Android recompresse chaque image
qu'il garde, et renvoyer sa copie abîmerait un peu plus la photo à chaque
synchronisation.

Avant qu'un contact soit supprimé chez Proton, l'application en garde une copie
dans la **corbeille** du compte. Si un contact a été modifié à la fois sur le
téléphone et chez Proton, la version de Proton est gardée et celle du téléphone
va dans la corbeille. *Restaurer* recrée le contact chez Proton ; les copies
sont gardées 90 jours par défaut, une durée réglable.

<p align="center"><img src="docs/images/android-trash-fr.png" alt="Corbeille" width="300"></p>

Une synchronisation qui supprimerait chez Proton plus de 10 contacts d'un coup
(un nombre réglable) ne supprime rien : elle attend que vous confirmiez les
suppressions ou que vous rétablissiez les contacts.

### Les notifications

L'application ne notifie que ce qui demande d'agir ou de savoir : des
suppressions en attente de réponse (avec *Confirmer* et *Rétablir les
contacts* dans la notification), un contact modifié des deux côtés, un
contact refusé par Proton, une session à renouveler, un échec de
synchronisation, et Proton injoignable depuis plus de deux heures.

Un téléphone laissé au repos coupe le réseau aux applications en arrière-plan,
et son service des contacts peut refuser une écriture pendant un moment. Ni
l'un ni l'autre ne mérite une alerte : Android réessaie plus tard. Un tel échec
paraît seulement sur la ligne du compte dans l'application ; la notification
vient si le téléphone a du réseau et que Proton reste injoignable, ou si le
service des contacts continue de refuser, pendant deux heures.

Un contact que Proton refuse, par exemple parce qu'un nom précède son adresse
de courriel, n'arrête pas la synchronisation : il reste tel quel sur le
téléphone, l'écran et une notification le nomment avec la raison donnée par
Proton, et il est renvoyé une fois corrigé. Chaque catégorie se coupe à part dans les réglages
des notifications d'Android.

<p align="center"><img src="docs/images/android-notification-fr.png" alt="Notification de conflit" width="450"></p>

### Ce qu'il faut savoir

- Android attend une trentaine de secondes après une modification avant de
  l'envoyer, pour envoyer d'un coup les modifications faites à la suite.
- Un nom phonétique ou un groupe choisis sur le téléphone ne sont pas envoyés
  à Proton.
- L'application Contacts recadre au carré la photo qu'on lui donne : une photo
  choisie sur le téléphone arrive carrée chez Proton.
- Retirer le compte, dans l'application ou dans les réglages d'Android, efface
  ses contacts du téléphone ; rien n'est supprimé chez Proton.

## Politique de signature (Code signing policy)

L'application Android est signée par la clé propre au projet. L'empreinte
SHA-256 de son certificat est donnée dans *Installation sur le téléphone* et
dans les notes de chaque version ; Android refuse une mise à jour signée par
une autre clé.

Les programmes Windows ne sont pas signés. Ce qui en répond, c'est leur
fabrication : chaque fichier d'une version est construit par la publication de
ce dépôt, sur les serveurs de GitHub, à partir des sources publiques d'une
étiquette, et le journal de cette construction reste lisible sous *Actions*.
Chaque fichier est publié avec son empreinte SHA-256, à comparer avec le fichier
téléchargé, comme le montre *Téléchargement*. Les fichiers de Mesa ajoutés au
zip Windows sont ceux de [mesa-dist-win](https://github.com/pal1000/mesa-dist-win),
tels que publiés par ce projet ; la publication vérifie leur archive avec
l'empreinte SHA-256 qui y est écrite.

**Confidentialité.** Ce programme ne transmet aucune information à d'autres
systèmes en réseau, sauf à la demande expresse de l'utilisateur ou de la
personne qui l'installe ou le fait fonctionner. Il ne parle qu'à Proton, pour
lire et écrire les contacts des comptes auxquels l'utilisateur se connecte, et
à Thunderbird, sur le même ordinateur.

---

# Partie 2 — Guide technique

Cette partie décrit le fonctionnement interne. Elle n'est pas nécessaire pour
se servir du programme.

## Architecture

```
core/        lire et écrire les contacts Proton : cartes, clés, chiffrement
service/     le serveur CardDAV : carnets, index, ETag, corbeille à la suppression
engine/      les opérations : réglages, sessions, connexion, service en marche
control/     le canal de commande du service : JSON sur HTTP, et son client
weblogin/    la connexion par le navigateur (session fork)
i18n/        les traductions : catalogues gettext intégrés au programme
version/     version, commit et empreinte du programme en marche
ui/          la fenêtre et l'icône de la barre des tâches (Fyne)
cmd/carddav-for-proton/   le programme : fenêtre, service, commandes, installateur
cmd/extract-strings/      fabrique le modèle de traduction à partir du code
cmd/demo-screens/         prend les captures de ce document
```

`core`, `service` et `engine` ne dépendent d'aucune boîte à outils graphique ni
d'aucune partie de Linux au-delà du trousseau qu'on leur donne : ils sont faits
pour être repris tels quels par une autre interface. Seuls `ui` et
`cmd/carddav-for-proton` appartiennent à Linux.

## Les contacts chez Proton

Proton garde chaque contact en plusieurs cartes :

- une **carte signée en clair** : le nom (`FN`), l'`UID` et les adresses de
  courriel ;
- une **carte chiffrée et signée** : tout le reste (téléphones, adresses,
  notes…) ;
- une **carte en clair** : les groupes (`CATEGORIES`).

Le service vérifie les signatures, déchiffre, et donne à Thunderbird une seule
vCard. À l'écriture, il découpe la vCard de la même façon, la signe et la
chiffre avec les clés du compte, et envoie les cartes à Proton. Le fichier d'un
contact porte le nom de son `UID` ; son ETag vient de la date de modification
et de la taille que Proton lui donne.

Pour répondre vite, chaque carnet tient un **index** de ses contacts,
enregistré dans `~/.cache/carddav-for-proton/` pour ne pas être reconstruit à
chaque démarrage.

## Connexion et sessions

La connexion passe par la *session fork* de Proton : le navigateur, où vous
vous connectez, remet une session au programme. Le programme se présente à
Proton comme un client tiers. Chaque carnet a sa propre session, gardée dans le
trousseau avec le mot de passe de clé dont elle a besoin ; le service la
reprend au démarrage et la renouvelle comme Proton l'exige.

## Où les choses sont gardées

| Quoi | Où |
|---|---|
| Réglages (carnets, port, délai de la corbeille, langue), sans secret | `~/.config/carddav-for-proton/config.json` |
| Sessions Proton et mot de passe local | le trousseau (Secret Service) |
| Index de chaque carnet | `~/.cache/carddav-for-proton/` |
| Copies des contacts supprimés | `~/.local/share/carddav-for-proton/trash/` |
| Canal de commande du service | `/tmp/carddav-for-proton-<uid>/control.sock`, dans un dossier que seul ce compte peut ouvrir |
| Le programme | `~/.local/bin/carddav-for-proton` |
| Le service | `~/.config/systemd/user/carddav-for-proton.service` |
| Icône à l'ouverture de session, entrée du menu | `~/.config/autostart/` et `~/.local/share/applications/`, fichier `carddav-for-proton.desktop` |

Sous Windows :

| Quoi | Où |
|---|---|
| Réglages, sans aucun secret | `%APPDATA%\carddav-for-proton\config.json` |
| Sessions Proton et mot de passe local | le Gestionnaire d'identification |
| Index de chaque carnet | `%LOCALAPPDATA%\carddav-for-proton\cache\` |
| Copies des contacts supprimés | `%LOCALAPPDATA%\carddav-for-proton\trash\` |
| Socket de contrôle du service | `%LOCALAPPDATA%\carddav-for-proton\control.sock` |
| Les programmes et Mesa | `%LOCALAPPDATA%\Programs\carddav-for-proton\` |
| Service et icône à l'ouverture de session | les valeurs `carddav-for-proton-service` et `carddav-for-proton` de `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` |
| Entrée du menu Démarrer, raccourci du bureau | `Proton contacts for Thunderbird.lnk` |

Le service n'écoute que sur `127.0.0.1`. Le fichier de réglages est réécrit par
le programme ; il n'a jamais besoin d'être modifié à la main.

## Le service en marche

- **Réglages appliqués en marche.** Le service surveille son fichier de
  réglages : un carnet ajouté, retiré, rendu modifiable ou reconnecté est pris
  en compte en quelques secondes, sans redémarrage.
- **Attente du trousseau.** Démarré avant l'ouverture de la session, le
  service réinterroge le trousseau toutes les 30 secondes jusqu'à son
  déverrouillage.
- **Un carnet ne retient pas les autres.** Chaque carnet ouvre sa session de
  son côté, en 90 secondes au plus, et il est servi dès qu'elle est ouverte. Un
  carnet qui n'a pas pu être ouvert est retenté toutes les 5 minutes.
- **Changements de réseau.** Les requêtes à Proton ont des délais, et les
  connexions inactives sont vérifiées : une connexion coupée par un VPN qui se
  reconnecte est remplacée au lieu de rester suspendue.

## Les versions

`carddav-for-proton version`, et l'onglet *État* pour la fenêtre, le service et
le programme installé, donnent :

```
0.1.0 (6777eaa, 2026-12-18, modified) · 621d1d71
```

le numéro de version, le commit, sa date, `modified` quand le programme a été
construit depuis une copie de travail modifiée, et les premiers caractères du
SHA-256 du fichier du programme. Deux programmes de même empreinte sont le même
fichier.

## Les traductions

Les textes du programme sont écrits en anglais et traduits par des catalogues
gettext intégrés au programme : `i18n/locale/<langue>.po`. Après avoir changé
un texte dans le code :

```
go run ./cmd/extract-strings > i18n/locale/carddav-for-proton.pot
msgmerge --update --no-location i18n/locale/fr.po i18n/locale/carddav-for-proton.pot
```

puis le même `msgmerge` pour chaque catalogue, et traduire ce qui est nouveau.
Les tests échouent tant que le modèle ne correspond pas au code, ou qu'un
catalogue est incomplet, contient une entrée floue (*fuzzy*), ou change un
espace réservé ou le nombre de lignes d'un texte.

## Les tests

```
go test ./...
```

Les tests remplacent Proton par une imitation qui applique ses règles pour les
cartes, les signatures et le chiffrement.

## Les captures de ce document

```
scripts/screenshots.sh
```

fait tourner la vraie fenêtre et le vrai service avec des contacts inventés,
dans un espace de noms à part où `/home/myuser` existe et où le port est libre,
puis photographie chaque onglet en anglais et en français dans `docs/images/`.
Le vrai dossier personnel et le service en marche ne sont pas touchés. Il faut
`xvfb-run`, ImageMagick, `unshare` et `ip`.

## Le fonctionnement de l'application Android

```
mobile/      le cœur Go pour Android, lié par gomobile : comptes, synchronisation, corbeille
cardfields/  une vCard en champs de carnet d'adresses de téléphone, et le retour
android/     l'application : compte Android, adaptateur de synchronisation, écrans
```

L'application reprend `core`, `engine` et `weblogin` sans changement :
gomobile les lie en une bibliothèque qu'appelle le code Kotlin. Le code Kotlin
n'utilise que les bibliothèques d'Android, sans dépendance extérieure.

**La synchronisation** passe par l'adaptateur de synchronisation d'Android, qui
accorde le réseau pendant qu'il tourne. Chaque contact du téléphone garde son
identifiant Proton et sa version. Un passage envoie d'abord les changements du
téléphone, puis reçoit ceux de Proton.

**La fusion** se fait par sorte de champ (`cardfields.Apply`) : la fiche que
Proton détient est relue, et seules les sortes de champs que le téléphone a
changées sont réécrites. Une adresse de courriel gardée garde son groupe, et
donc les clés et réglages que Proton y attache.

**Les photos** voyagent dans la carte chiffrée, sous forme d'image intégrée à
la carte. Android recompresse chaque photo qu'il reçoit, si bien que la photo
relue ne correspond jamais à celle écrite : chaque contact garde l'empreinte
de la photo que détient Proton et celle de la photo telle que le téléphone l'a
stockée, et une photo n'est envoyée que si celle du téléphone ne correspond
plus à la seconde empreinte. Un contact écrit par une version antérieure de
l'application est relu une fois, pour recevoir sa photo.

**Les sessions** sont chiffrées par une clé du magasin de clés Android, qui ne
quitte jamais le téléphone ; les sauvegardes Android en sont exclues. Un compte
s'ouvre avec les jetons enregistrés, renouvelés seulement quand Proton le
demande, et les opérations sur un même compte passent l'une après l'autre :
deux renouvellements simultanés de la même session font que Proton la ferme.

**La construction** :

```
scripts/android.sh            # un APK d'essai, signé par la clé de débogage
scripts/android.sh release    # l'APK publié, signé par la clé de publication
```

Il faut Go, gomobile, le SDK Android avec son NDK, Gradle et un JDK 17 ou plus
récent. La version de l'application est celle de `version/version.go`.
L'action de publication construit et signe l'APK sur GitHub ; la clé n'y est
gardée que dans les secrets du dépôt. Un contrôle lancé à chaque construction
vérifie que chaque langue a tous les textes, avec les mêmes paramètres.

Les captures de l'application sont prises sur un téléphone, avec un compte
d'essai aux contacts inventés, puis anonymisées.

## Le fonctionnement du programme Windows

Le programme Windows est le code du programme Linux ; ce qui diffère est dans
les fichiers `*_windows.go` de `cmd/carddav-for-proton` et dans
`i18n/system_windows.go`.

- **Deux programmes.** Un programme Windows est soit un programme console,
  soit un programme fenêtré. `carddav-for-proton.exe` est compilé pour la
  console et donne les commandes ; `carddav-for-proton-window.exe`, compilé du
  même code, n'ouvre pas de console et fait tourner la fenêtre. Le service
  installé pour l'ouverture de session est le programme fenêtré lancé avec
  `serve`, pour qu'aucune console ne s'ouvre.
- **La langue.** Sans variable d'environnement qui la nomme, la langue est la
  première langue d'affichage des paramètres de Windows que le programme
  parle.
- **OpenGL et Mesa.** Windows charge `opengl32.dll` avant le démarrage du
  programme : depuis le dossier du programme s'il en contient un, depuis celui
  du système sinon. Mesa ne peut donc pas être choisi une fois le programme
  lancé, et ne doit pas être posé à côté de lui, où il remplacerait le pilote
  de toute carte graphique. La fenêtre demande donc sa version à l'OpenGL du
  système ; en dessous de 2.1, elle place dans le dossier `mesa` un lien vers
  son propre fichier (une copie là où les liens sont refusés), le lance depuis
  là avec `GALLIUM_DRIVER=llvmpipe`, et se retire. L'autre voie de Mesa, par
  DirectX 12, échoue dans les machines virtuelles.
- **Arrêt et mise à jour.** Windows n'a pas systemd : la fenêtre demande au
  service de s'arrêter par le canal de contrôle. Windows refuse d'écrire
  par-dessus un programme qui tourne, mais permet de le renommer :
  l'installation met le fichier en marche de côté en `.old`, pose le nouveau,
  redémarre le service, et supprime l'ancien fichier à l'installation
  suivante.
- **La compilation.** `scripts/windows.sh` compile les deux programmes sous
  Linux avec MinGW-w64, avec l'icône, la version et le manifeste de
  `cmd/carddav-for-proton/winres`. La publication y ajoute Mesa, de
  `mesa-dist-win`, dont elle fixe la version et l'empreinte SHA-256, avec les
  licences de Mesa et de LLVM dans `mesa\LICENSES.txt` ; les essais tournent
  aussi sous Windows.

## Licence

MIT ; voir [LICENSE](LICENSE).
