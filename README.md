# Peons (Windows only)

**Un petit bonhomme par session Claude Code, sur une île d'herbe qui flotte sur ton bureau.**

Tu lances trois, quatre, sept sessions Claude Code. Tu peux voir d'un coup d'oeil quel Claude travailles, attend ta réponse, lequel a des sous-agents qui tournent et lequel n'a pas bougé depuis vingt minutes.

Plus besoin de faire le tour des terminaux. Un coup d'œil sur l'île et tu sais : chaque bonhomme mime ce que fait **son** agent, en direct.

<p align="center">
  <img src="docs/img/scene.gif" alt="Cinq bonhommes sur la même île : un mineur, un qui brandit un panneau « ! », un écrasé par un piston, un content, un endormi" width="100%">
</p>

De gauche à droite : en train de travailler, attend une réponse, compacte son contexte, attend que son sous-agent finisse sa tâche, inactif depuis X temps. 
Pas de fenêtre à ouvrir, les Clawd restent au-dessus des autres fenêtres, en transparence, et tu peux les glisser là où tu veux.

## Installation

Windows uniquement.

### Depuis le terminal (CLI)

Une commande :

```
claude plugin install peons --marketplace aero-md/peons
```

### Depuis l'application de bureau

Dans l'onglet **Code** (Git requis) : **Plug-ins** → **Ajouter** → **Ajouter une marketplace** → **Ajouter depuis un dépôt**, entre `aero-md/peons`, puis ajoute **peons**.

### Premier démarrage et mises à jour

Au démarrage de la prochaine session, le plugin branche les hooks et télécharge `peons.exe` depuis les releases GitHub (SHA-256 vérifié). Le tout premier démarrage peut afficher « erreur normale au premier lancement » : l'exe est encore en cours de téléchargement, sans conséquence. Les sessions déjà ouvertes ne sont prises en compte qu'à leur redémarrage.

Mises à jour : `/peons:update` pour l'exe ; pour le plugin, `claude plugin marketplace update peons` puis `claude plugin update peons@peons` (sans la première, la seconde ne voit pas la nouvelle version). Si d'anciens hooks de peons traînent dans `~/.claude/settings.json`, l'application le signale : retire-les, sinon chaque événement arrive en double. Mise à jour automatique du plugin, commandes, fonctionnement du hook, architecture : tout est dans [`docs/technique.md`](docs/technique.md).

## Ce que chaque état veut dire

### Actif 

<table>
<tr>
<td align="center" width="33%"><img src="docs/img/mining.gif" alt="Le clawd creuse une roche" width="200"><br><b>Il creuse</b><br>Claude travaille. La roche se fend peu à peu (ici en accéléré), explose au bout d'une minute, puis une neuve tombe du ciel.</td>
<td align="center" width="33%"><img src="docs/img/alert.gif" alt="Le clawd brandit un panneau « ! »" width="200"><br><b>Panneau « ! »</b><br>Claude attend une réponse ou une permission. C'est le seul qui a vraiment besoin de toi.</td>
<td align="center" width="33%"><img src="docs/img/compacting.gif" alt="Un piston écrase le clawd" width="200"><br><b>Écrasé par un piston</b><br>Claude compacte son contexte.</td>
</tr>
</table>

### Inactif

Le temps passe, l'humeur change. Le temps entre chaque humeur peut être configuré dans les réglages.

<table>
<tr>
<td align="center" width="33%"><img src="docs/img/content.gif" alt="Le clawd content, yeux fermés en sourire" width="200"><br><b>Content</b><br>Claude vient de finir une réponse.</td>
<td align="center" width="33%"><img src="docs/img/normal.gif" alt="Le clawd neutre" width="200"><br><b>Neutre</b><br>Rien à signaler (c'est aussi son état au démarrage).</td>
<td align="center" width="33%"><img src="docs/img/triste.gif" alt="Le clawd triste" width="200"><br><b>Triste</b><br>Il n'a rien à faire.</td>
</tr>
<tr>
<td align="center" width="33%"><img src="docs/img/endormi.gif" alt="Le clawd dort, bulles de Z" width="200"><br><b>Endormi</b><br>Il dort jusqu'à ce que tu lui reparles.</td>
<td align="center" width="33%"><img src="docs/img/bench.gif" alt="Le clawd fait de la fonte sur un banc" width="200"><br><b>Au banc</b><br>Endormi depuis longtemps, il se réveille 20 s toutes les 15 min pour faire du développé couché. Puis il se rendort.</td>
<td></td>
</tr>
</table>



### Animations de changement d'état

<table>
<tr>
<td align="center" width="50%"><img src="docs/img/portail.gif" alt="Un clawd tombe d'un portail bleu" width="240"><br><b>Nouvelle session</b><br>Un portail s'ouvre, le clawd en tombe.</td>
<td align="center" width="50%"><img src="docs/img/snap.gif" alt="Le clawd se désagrège en poussière" width="240"><br><b>Session terminée</b><br>Il se désagrège en poussière, façon Thanos, et les autres se resserrent. Même chose si tu fermes le terminal.</td>
</tr>
<tr>
<td align="center" width="50%"><img src="docs/img/resume.gif" alt="Deux engrenages tournent au-dessus de la tête du clawd" width="240"><br><b><code>/resume</code></b><br>Deux engrenages tournent au-dessus de sa tête. Il se rappelle...</td>
<td align="center" width="50%"><img src="docs/img/clear.gif" alt="Le clawd explose en pixels puis se reconstitue" width="240"><br><b><code>/clear</code></b><br>Il explose en pixels et se reconstitue. Le même Clawd, mais différent.</td>
</tr>
</table>

## Et les sous-agents ?

Quand une session lance des sous-agents (l'outil Agent), une petite particule flotte au-dessus de la tête du clawd pour chacun d'eux. Tu vois d'un coup d'œil combien bossent pour lui, sans que son corps change.

<p align="center">
  <img src="docs/img/sous-agents.gif" alt="Un mineur avec trois particules au-dessus de la tête, un clawd content avec deux particules vertes" width="70%">
</p>

- **Blanche, grande** : le sous-agent utilise des outils.
- **Blanche, petite** : il est vivant mais muet depuis plus de 10 s.
- **Verte** : la session principale a fini son tour et attend ses sous-agents.

Au-delà de 4, elles s'empilent en quinconce sur 3 rangées réparties à parts égales, sans déborder sur les voisins. Au-delà de 11, une flèche prend la dernière place.

Un sous-agent sans nouvelles depuis 2 minutes est oublié (au cas où il n'aurait jamais dit au revoir).

## Les équipes : `/peons:crew`

Un gros chantier ? Une session peut devenir **chef d'équipe** : elle découpe l'objectif en tâches, recrute des ouvriers (de vraies sessions Claude Code, chacune dans son onglet de Windows Terminal), leur écrit et suit leur avancement. Sur l'île, chaque équipe a son matériau.

```
/peons:crew Ajoute l'export CSV et la page de statistiques, avec leurs tests
```

<p align="center">
  <img src="docs/img/equipes.gif" alt="Sept clawd sur une île : un clawd classique, une équipe or (chef casqué qui mine, un ouvrier qui tient sa pioche, un autre qui brandit un panneau) et une équipe fer (chef endormi, casque posé au sol, un ouvrier qui mine, un autre écrasé par un piston)" width="100%">
</p>

De gauche à droite : un clawd hors équipe, qui garde son allure habituelle ; l'équipe **or** (le chef creuse sous son casque, un ouvrier tient sa pioche, l'autre attend ta réponse) ; l'équipe **fer** (le chef dort, casque posé au sol, un ouvrier creuse, l'autre compacte son contexte).

### Équipe ou sous-agents ?

Les sous-agents restent le bon outil pour des tâches courtes sur un même sujet : chercher, lire, corriger un détail. Le crew sert aux features qui demandent plusieurs tâches longues qui doivent avancer ensemble, dans un seul dépôt ou dans plusieurs :

- chaque ouvrier travaille dans le dossier que le chef lui donne : le même dépôt pour tous (chacun sur sa partie), ou chacun le sien, avec le CLAUDE.md et les réglages de ce projet ;
- tu vois chacun dans son onglet, tu peux lui parler et valider ses actions ;
- un ouvrier peut lancer ses propres sous-agents, et il tient des heures, `/compact` compris ;
- le chef tient la coordination : qui touche à quoi, ce que les tâches partagent, l'ordre de livraison, les comptes rendus.

En échange, chaque ouvrier coûte une session complète.

### Ce que fait le chef

1. Il fonde l'équipe : son clawd met le casque de mineur et l'équipe reçoit sa couleur.
2. Il te propose un plan, une tâche par ouvrier, et attend ton feu vert.
3. Il recrute : chaque ouvrier est une nouvelle session Claude Code, ouverte dans un onglet de Windows Terminal avec sa tâche comme premier message. Claude Code te demande l'autorisation à chaque recrutement (sauf si tu l'accordes une fois pour toutes).
4. Il suit : qui travaille, qui attend ta réponse, qui a fini et depuis quand, et le contexte de chacun. Chef et ouvriers s'écrivent par la messagerie entre sessions de Claude Code ; les ouvriers lui envoient un compte rendu quand ils ont fini.
5. Il ne répond jamais à une permission à ta place : quand un ouvrier attend, il te dit lequel et pourquoi.

### Sur l'île

<table>
<tr>
<td align="center" width="50%"><img src="docs/img/recrutement.gif" alt="Un chef casqué creuse ; deux ouvriers tombent chacun d'un portail à sa droite, prennent leur pioche et se mettent à creuser" width="320"><br><b>Recrutement</b><br>Chaque ouvrier tombe de son portail, à droite de son chef, prend sa pioche et se met au travail.</td>
<td align="center" width="50%"><img src="docs/img/materiaux.gif" alt="Six mineurs, chacun avec une pioche d'un matériau différent" width="320"><br><b>Six matériaux</b><br>Bois, cuivre, fer, or, netherite et diamant.</td>
</tr>
</table>

- **Une équipe, un bloc** : le chef, puis ses ouvriers à sa droite.
- **Une couleur par équipe**, tirée au hasard. La couleur de la pioche par défaut (le diamant, sauf réglage) ne sort que quand les cinq autres sont prises ; au-delà de six équipes, les couleurs reprennent dans l'ordre de création.
- **Les ouvriers** ont la pioche de leur équipe : en main pour creuser, tenue au repos, posée à côté d'eux pour dormir.
- **Le chef** porte un casque de mineur à lampe, qu'il pose au sol devant lui pour dormir ou se faire compacter.
- **Hors équipe, rien ne change** : tes autres sessions gardent leur clawd habituel.
- Une équipe vit jusqu'au départ de son dernier membre, chef compris, et survit à un redémarrage de Peons. Un ouvrier qui fait `/clear` ou `/resume` garde sa place.

Bon à savoir :

- Chaque ouvrier est une session complète : il consomme autant qu'une session ouverte à la main. Une tâche par ouvrier, assez grosse pour valoir le coup.
- Il faut Claude Code 2.1.234 ou plus récent (messagerie entre sessions sous Windows), `claude` dans le `PATH`, et Windows Terminal (sinon chaque ouvrier s'ouvre dans une console).
- Les outils du chef viennent du serveur MCP du plugin (`peons.exe mcp`), que Claude Code lance dans chaque session.
- Si tu avais déjà Peons : `claude plugin marketplace update peons` puis `claude plugin update peons@peons`, et `/peons:update` (l'exe ne se met pas à jour tout seul). Quitte ensuite Peons depuis son icône, le prochain événement le relancera dans sa nouvelle version, et redémarre tes sessions Claude Code.

## Au survol, les détails

Passe la souris sur un bonhomme : une petite étiquette (Windows) apparaît avec

- le titre de la session (celui de l'onglet de ton terminal), et le dossier du projet dessous ;
- son état et depuis combien de temps, et l'outil en cours (`Bash`, `Edit`...) ;
- une **barre de contexte** : elle se remplit, et vire du vert au rouge à l'approche de la limite, avec le nombre de tokens restants. C'est une estimation, mais bien assez bonne pour savoir qui va bientôt avoir besoin d'un `/compact`.

## Un clic

Un clic sur un bonhomme met au premier plan le terminal de sa session et le fait clignoter. Dans Windows Terminal, l'onglet est retrouvé par son titre (UI Automation) : c'est une solution bancale, un onglet n'étant relié ni à un PID ni à `WT_SESSION`. Sans correspondance (titre dupliqué, tronqué ou changé à la main), seule la fenêtre passe au premier plan.

Le clic attend le délai du double-clic de Windows (500 ms par défaut) avant d'agir : un double-clic n'ouvre que les réglages, sans faire sauter le terminal au premier plan.

## Un clic droit

Un clic droit sur un bonhomme ouvre son menu, dans le style de l'étiquette (qui reste affichée tant qu'il est ouvert) :

- **Terminer la session** : un premier clic demande confirmation, le second ferme Claude Code et tout ce qu'il a lancé (shells, serveurs MCP, processus en arrière-plan). Le bonhomme part aussitôt. La session reste reprenable avec `/resume` ;
- **Chapeau** : de quoi reconnaître tes sessions d'un coup d'œil. Un sous-menu avec 14 chapeaux (béret, couronne, sombrero, casque viking, bouffon…), que le bonhomme garde au `/resume` et au `/clear` et d'un lancement à l'autre ; il les pose devant lui pour dormir, et un chef d'équipe porte son casque à la place ;
- **Options** : les réglages, ce bonhomme choisi, sans passer par un clic qui mettrait son terminal au premier plan.

Le menu se ferme quand la souris s'en éloigne, ou au clic sur l'île.

## Les réglages

Un double-clic sur l'île (ou « Options » dans le clic droit, ou « Réglages » dans le menu de l'icône de la zone de notification) ouvre une vraie fenêtre de réglages, sur l'herbe ou la terre de l'île, au choix :

- **Affichage** : « toujours au premier plan » (décoché, les autres fenêtres peuvent recouvrir les clawd), la taille des clawd (de 1× à 8×, réduite toute seule tant qu'ils ne tiennent pas dans la largeur de l'écran), celle de l'étiquette de survol (de 1× à 4× par quarts, à part), l'île, qui grandit toute seule avec le nombre de bonhommes (50 affichés au plus), ou que tu peux fixer à la main, ou carrément cacher, « toujours afficher » l'île, même quand aucune session n'est ouverte, et le « chapeau automatique », qui coiffe chaque nouveau bonhomme d'un chapeau au hasard (pas deux pareils tant qu'il en reste de libres), la pioche par défaut, le matériau de la pioche des clawd hors équipe (diamant d'origine ; les équipes évitent celui choisi), et le thème de la fenêtre de réglages, herbe ou terre. Survoler un réglage (ou sa pastille ⓘ) l'explique ;
- **Comportement** : la durée des humeurs, content, neutre, triste (de 0 min, la phase est sautée, à « toujours », le clawd y reste), et le délai après lequel une session silencieuse s'en va (30 min à 24 h, ou jamais) ;
- la liste des sessions et le détail de celle que tu as choisie.

On la déplace en l'attrapant par son titre, on l'agrandit en tirant son bord bas.

## Depuis les sources

```powershell
.\build.ps1 -Out "$env:LOCALAPPDATA\peons\peons.exe"
claude plugin marketplace add .
claude plugin install peons@peons
```

Ça lance les tests, produit `peons.exe` (un seul fichier, sans DLL) à l'endroit où les hooks du plugin l'attendent, puis installe le plugin depuis ta copie du dépôt.

## D'où ça vient

Peons est **inspiré de [Notchi](https://github.com/sk-ruban/notchi)**, l'app macOS de sk-ruban où une petite mascotte vit dans l'encoche du Mac et réagit à Claude Code.

Licences, attributions et origine des images et de la police : voir [`LICENSE`](LICENSE) et [`UPSTREAM.md`](UPSTREAM.md).
