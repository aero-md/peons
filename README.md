# Peons

**Un petit bonhomme par session Claude Code, sur une île d'herbe qui flotte sur ton bureau.**

<p align="center">
  <img src="docs/img/scene.gif" alt="Cinq bonhommes sur la même île : un mineur, un qui brandit un panneau « ! », un écrasé par un piston, un content, un endormi" width="100%">
</p>

Tu lances trois, quatre, sept sessions Claude Code. Laquelle travaille ? Laquelle attend ta réponse ? Laquelle n'a pas bougé depuis vingt minutes ?

Plus besoin de faire le tour des terminaux : chaque clawd mime en direct ce que fait **son** agent. L'île reste au-dessus de tes fenêtres, et tu la glisses où tu veux.

## Installation

Windows uniquement. Une commande :

```
claude plugin install peons --marketplace aero-md/peons
```

Ouvre ensuite une nouvelle session Claude Code : le premier clawd débarque.

<details>
<summary>Depuis l'application de bureau Claude</summary>
<br>

Dans l'onglet **Code** (Git requis) : **Plug-ins** → **Ajouter** → **Ajouter une marketplace** → **Ajouter depuis un dépôt**, entre `aero-md/peons`, puis ajoute **peons**.

</details>

<details>
<summary>Une erreur au premier lancement, ou un clawd qui manque ?</summary>
<br>

- « Erreur normale au premier lancement » : `peons.exe` est encore en cours de téléchargement, rien à faire.
- Les sessions ouvertes avant l'installation n'apparaissent qu'une fois redémarrées.

</details>

## Un coup d'œil suffit

### Au travail

<table>
<tr>
<td align="center" width="33%"><img src="docs/img/mining.gif" alt="Le clawd creuse une roche" width="200"><br><b>Il creuse</b><br>Claude travaille.</td>
<td align="center" width="33%"><img src="docs/img/alert.gif" alt="Le clawd brandit un panneau « ! »" width="200"><br><b>Il brandit un panneau</b><br>Claude attend ta réponse ou une permission. C'est le seul qui a vraiment besoin de toi.</td>
<td align="center" width="33%"><img src="docs/img/compacting.gif" alt="Un piston écrase le clawd" width="200"><br><b>Il se fait écraser</b><br>Claude compacte son contexte.</td>
</tr>
</table>

### Au repos

Plus tu le laisses de côté, plus son humeur baisse.

<table>
<tr>
<td align="center" width="33%"><img src="docs/img/content.gif" alt="Le clawd content, yeux fermés en sourire" width="200"><br><b>Content</b><br>Il vient de finir.</td>
<td align="center" width="33%"><img src="docs/img/normal.gif" alt="Le clawd neutre" width="200"><br><b>Neutre</b><br>Rien à signaler.</td>
<td align="center" width="33%"><img src="docs/img/triste.gif" alt="Le clawd triste" width="200"><br><b>Triste</b><br>Il n'a rien à faire.</td>
</tr>
<tr>
<td align="center" width="33%"><img src="docs/img/endormi.gif" alt="Le clawd dort, bulles de Z" width="200"><br><b>Endormi</b><br>Reparle-lui pour le réveiller.</td>
<td align="center" width="33%"><img src="docs/img/bench.gif" alt="Le clawd fait de la fonte sur un banc" width="200"><br><b>Au banc</b><br>De temps en temps, il se lève pour une série de développé couché. Puis il se rendort.</td>
<td></td>
</tr>
</table>

### Entrées et sorties

<table>
<tr>
<td align="center" width="50%"><img src="docs/img/portail.gif" alt="Un clawd tombe d'un portail bleu" width="240"><br><b>Nouvelle session</b><br>Il tombe d'un portail.</td>
<td align="center" width="50%"><img src="docs/img/snap.gif" alt="Le clawd se désagrège en poussière" width="240"><br><b>Session terminée</b><br>Il part en poussière, façon Thanos.</td>
</tr>
<tr>
<td align="center" width="50%"><img src="docs/img/resume.gif" alt="Deux engrenages tournent au-dessus de la tête du clawd" width="240"><br><b><code>/resume</code></b><br>Il se rappelle...</td>
<td align="center" width="50%"><img src="docs/img/clear.gif" alt="Le clawd explose en pixels puis se reconstitue" width="240"><br><b><code>/clear</code></b><br>Le même clawd, mais différent.</td>
</tr>
</table>

## Les sous-agents, au-dessus de sa tête

Une étoile par sous-agent lancé.

<p align="center">
  <img src="docs/img/sous-agents.gif" alt="Un mineur avec trois particules au-dessus de la tête, un clawd content avec deux particules vertes" width="70%">
</p>

**Grande et blanche**, il bosse. **Petite et blanche**, il est silencieux depuis un moment. **Verte**, la session a fini son tour et l'attend.

## Un gros chantier ? Monte une équipe

```
/peons:crew Ajoute l'export CSV et la page de statistiques, avec leurs tests
```

Ta session devient **chef d'équipe**. Elle découpe le travail, te propose un plan, puis recrute des ouvriers : de vraies sessions Claude Code, chacune dans son onglet.

<p align="center">
  <img src="docs/img/equipes.gif" alt="Sept clawd sur une île : un clawd classique, une équipe or (chef casqué qui mine, un ouvrier qui tient sa pioche, un autre qui brandit un panneau) et une équipe fer (chef endormi, casque posé au sol, un ouvrier qui mine, un autre écrasé par un piston)" width="100%">
</p>

- **Tu gardes la main.** Rien ne démarre sans ton feu vert, et le chef ne répond jamais à une permission à ta place.
- **Le chef coordonne.** Il répartit les tâches, suit l'avancement et te dit qui t'attend.
- **Tu peux parler à chaque ouvrier**, directement dans son onglet.
- **Un ou plusieurs dépôts.** Chaque ouvrier travaille dans le dossier que le chef lui donne.

<table>
<tr>
<td align="center" width="50%"><img src="docs/img/recrutement.gif" alt="Un chef casqué creuse ; deux ouvriers tombent chacun d'un portail à sa droite, prennent leur pioche et se mettent à creuser" width="320"><br><b>Le chef porte le casque</b><br>Ses ouvriers débarquent à sa droite, pioche en main.</td>
<td align="center" width="50%"><img src="docs/img/materiaux.gif" alt="Six mineurs, chacun avec une pioche d'un matériau différent" width="320"><br><b>À chaque équipe son matériau</b><br>Bois, cuivre, fer, or, netherite et diamant.</td>
</tr>
</table>

> [!NOTE]
> Chaque ouvrier consomme autant qu'une session complète. Pour une tâche courte, les sous-agents suffisent. Prérequis : Claude Code 2.1.234 ou plus récent, et de préférence Windows Terminal.

## Quatorze chapeaux

Pour reconnaître tes sessions, ou juste parce qu'un brain slug, c'est classe. Choisis-en un au clic droit, ou laisse Peons coiffer les nouveaux venus au hasard.

<p align="center">
  <img src="docs/img/chapeaux.gif" alt="Sept clawd coiffés : couronne, sombrero, brain slug, casque viking (il creuse), haut-de-forme, casquette à hélice, bouffon" width="100%">
</p>

## Tout à portée de souris

| Geste | Ce qui se passe |
|---|---|
| **Survol** | Le titre de la session, son état, l'outil en cours et une barre de contexte, pour voir venir le `/compact` |
| **Clic** | Son terminal passe au premier plan |
| **Clic droit** | Changer de chapeau, ouvrir les réglages ou terminer la session |
| **Glisser** | L'île te suit |
| **Double-clic** | Les réglages |

## Avec ou sans île

Cache l'île dans les réglages, puis glisse tes clawd en bas de l'écran : ils se posent directement sur la barre des tâches, ou sur le bord de l'écran si elle est masquée.

<p align="center">
  <img src="docs/img/sans-ile.gif" alt="Cinq clawd sans île, debout sur la barre des tâches : un content, un mineur, un qui brandit un panneau « ! », un neutre, un endormi" width="100%">
</p>

## À ta sauce

Taille des clawd, longueur de l'île, durée des humeurs, matériau de la pioche, thème herbe ou terre : tout se règle dans une fenêtre en pixel art, et s'applique aussitôt.

## Mettre à jour

L'application, depuis Claude Code :

```
/peons:update
```

Le plugin, depuis un terminal :

```
claude plugin marketplace update peons
claude plugin update peons@peons
```

Quitte ensuite Peons depuis son icône près de l'horloge et redémarre tes sessions : il se relance tout seul.

## Sous le capot

Compilation depuis les sources, options, architecture : tout est dans la [documentation technique](docs/technique.md).

Peons est inspiré de [Notchi](https://github.com/sk-ruban/notchi), l'app macOS de sk-ruban où une petite mascotte vit dans l'encoche du Mac et réagit à Claude Code. Licences et attributions : [`LICENSE`](LICENSE) et [`UPSTREAM.md`](UPSTREAM.md).
