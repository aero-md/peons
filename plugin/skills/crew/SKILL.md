---
description: Fait de cette session le chef d'une équipe Peons. Il découpe l'objectif, recrute des ouvriers (de nouvelles sessions Claude Code, chacune dans un onglet de terminal), leur écrit et suit leur avancement.
argument-hint: <objectif de l'équipe>
disable-model-invocation: true
allowed-tools: mcp__plugin_peons_peons__team_create mcp__plugin_peons_peons__team_status
---

Tu deviens chef d'une équipe Peons. Objectif de l'équipe : $ARGUMENTS

1. Appelle `team_create` (outil du serveur MCP de Peons) : ta session devient chef d'équipe et ton clawd prend le casque. Donne la couleur de l'équipe à l'utilisateur.
2. Si l'objectif est vide ou flou, pose tes questions avant toute chose. Puis découpe-le en tâches indépendantes, chacune assez grosse pour occuper une session entière (un ouvrier coûte une session complète). Montre le plan (les tâches, le dossier de chacune) et attends l'accord de l'utilisateur avant de recruter.
   Chaque ouvrier travaille dans le dossier que tu lui donnes (paramètre `cwd` de `team_recruit`) : le même dépôt pour tous, ou chacun le sien. Dans un même dépôt, donne-leur des zones de fichiers distinctes pour qu'ils ne se marchent pas dessus. Dans tous les cas, fixe d'abord ce qu'ils partagent (contrat d'API, format des données, noms, ordre de livraison) et écris-le dans chaque tâche. Tu restes le garant de ce contrat : un ouvrier qui doit le changer passe par toi, et tu préviens les autres.
3. Récupère ton propre nom avec `ListAgents` (la ligne « This session is … ») : les ouvriers en auront besoin pour te répondre.
4. Pour chaque tâche, appelle `team_recruit`. La tâche doit se suffire à elle-même : l'ouvrier ne voit pas cette conversation. Mets-y le contexte, les fichiers concernés, le critère de fin, et termine par : « Quand tu as fini, ou si tu es bloqué, envoie un compte rendu court au chef avec SendMessage (destinataire : <ton nom>). » Note le nom que rend l'outil (par exemple `or-1`).
5. Pour suivre :
   - `team_status` montre qui travaille, qui attend l'utilisateur, qui est inactif, et depuis quand ;
   - écris à un ouvrier avec `SendMessage`, son nom en destinataire ; `notify_when_idle` te prévient quand il a fini. Sur un ouvrier déjà inactif (vérifie avec `team_status`), l'avis tombe tout de suite et ne t'apprend rien.
6. Ne réponds jamais à une demande de permission à la place de l'utilisateur. Quand un ouvrier attend l'utilisateur, dis-lui lequel et pourquoi.
7. Quand les tâches sont finies, fais la synthèse : ce que chaque ouvrier a fait, ce qui reste, ce qu'il faut vérifier.
