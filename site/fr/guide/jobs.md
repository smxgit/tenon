# Les tâches de fond

Une **tâche** (job) est un travail fait en dehors de la requête :
envoyer un mail, redimensionner une image, appeler un service lent. Le
module `jobs` garde les tâches dans la base de données de l'application,
relance celles qui échouent avec des délais croissants, et exécute les
tâches planifiées une fois par créneau, quel que soit le nombre
d'instances.

## Installer

```sh
tenon add jobs
```

`tenon add jobs` ajoute la migration des tables des tâches (un fichier
par base ; celui de votre pilote s'exécute) et la ligne de câblage. La file démarre alors après la base et ses
migrations, et s'arrête avant elle.

<<< @/code/examples/jobs/main.go#wire

## Définir une tâche

Une tâche est une fonction typée : son argument est une struct, gardée
en JSON avec la tâche.

<<< @/code/examples/jobs/main.go#define

`jobs.Define` donne à la tâche un nom, unique dans l'application, et
renvoie un `*jobs.Job[Confirmation]` pour la mettre en file. Ses
options : `jobs.OnQueue("mail")` (une file avec ses propres workers),
`jobs.MaxAttempts(n)`, `jobs.Timeout(d)`.

Ce que renvoie la fonction décide de la suite :

| Renvoyé | Ensuite |
| --- | --- |
| `nil` | la tâche est terminée |
| une erreur | elle est relancée plus tard : 15 s, 30 s, 1 min… jusqu'à 6 h entre deux essais, 10 essais en tout |
| `jobs.RetryIn(d, err)` | elle est relancée après `d`, toujours compté comme un essai |
| `jobs.Cancel(err)` | elle échoue aussitôt, sans nouvel essai |

Une tâche s'exécute **au moins une fois** : si une instance s'arrête
pendant qu'elle tourne, elle est relancée ailleurs. Écrivez-la pour que
l'exécuter deux fois ne fasse pas de dégât, par exemple en notant ce
qu'elle a déjà fait.

## Mettre en file

<<< @/code/examples/jobs/main.go#enqueue

Mise en file dans un `db.Tx`, la tâche fait partie de la transaction : si
la transaction est annulée (rollback), la tâche n'a jamais existé, et aucun mail ne
part pour une commande qui n'est pas là. Mise en file en dehors, elle est
enregistrée aussitôt.

`jobs.In(d)` et `jobs.At(t)` retardent la tâche ; `jobs.Unique(key)`
refuse une seconde tâche du même nom et de la même clé tant que la
première attend ou tourne :

<<< @/code/examples/jobs/main.go#unique

## Les planifications

`jobs.Schedule(q, name, spec, fn)` exécute `fn` à chaque créneau d'une
spécification cron, dans `jobs.timezone` :

| Spécification | S'exécute |
| --- | --- |
| `0 3 * * *` | chaque jour à 3 h |
| `*/15 * * * 1-5` | toutes les 15 minutes, du lundi au vendredi |
| `@hourly`, `@daily`, `@weekly`, `@monthly` | |
| `@every 10m` | toutes les 10 minutes (une minute au moins) |

Chaque créneau s'exécute une fois pour toutes les instances. Après un
moment sans instance démarrée, seul le dernier créneau manqué
s'exécute.

## La configuration

<<< @/code/examples/jobs/config/application.yaml#config{yaml}

`jobs.enabled: false` empêche une instance d'exécuter des tâches tout en
lui laissant les mettre en file : des instances servent les requêtes,
d'autres exécutent les tâches.

## Suivre et tester

La page Jobs de la Dev UI liste les tâches par état (en file, en cours,
terminées, échouées, annulées), avec leurs arguments et leur dernière
erreur, et en relance ou en annule une. La file est un composant :
`/readyz` en rend compte.

Dans un test, réglez `jobs.enabled: false` et appelez `q.Drain(ctx)` :
il exécute chaque tâche due, et celles qu'elles mettent en file, dans le
test lui-même. `q.List` renvoie les tâches dans un état donné. Le test
obtient la file en enveloppant la fonction de câblage :

<<< @/code/examples/jobs/main_test.go#start

## Code complet

::: details main.go
<<< @/code/examples/jobs/main.go
:::
