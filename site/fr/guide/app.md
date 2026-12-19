# L'application

Une application Tenon est un seul programme Go. Sa fonction `main`
confie à Tenon une **fonction de câblage**, qui dit de quoi l'application
est faite : ses routes, ses composants, les modules qu'elle utilise. Rien
n'est trouvé en parcourant des dossiers ou par convention de nommage : ce
qui n'est pas dans la fonction de câblage n'est pas dans l'application.

## Lancer et câbler

<<< @/code/examples/app/main.go#main

`tenon.Run` lit la configuration, appelle `wire`, démarre les composants,
puis sert les requêtes jusqu'à ce que le programme reçoive `SIGINT`
(Ctrl-C) ou `SIGTERM` (envoyé par `docker stop`, systemd ou Kubernetes),
et s'arrête proprement. Si quelque chose échoue avant de servir, comme
une clé de configuration invalide ou une base de données qui ne répond
pas, il affiche l'erreur et sort avec le code 1 : l'application ne
tourne jamais à moitié câblée.

`wire` renvoie une `error` : renvoyez-en une pour arrêter le démarrage
avec votre propre message.

## Les composants : démarrer et arrêter

Un **composant** est une valeur qui a du travail à faire avant que
l'application serve, ou après son arrêt : un pool de connexions, un
cache à remplir, un travailleur en arrière-plan. `a.Add` l'enregistre
sous un nom :

<<< @/code/examples/app/main.go#component

Tenon appelle `Start` sur chaque composant, dans l'ordre où ils ont été
ajoutés, avant de servir la première requête, puis `Stop` dans l'ordre
inverse à l'arrêt, après la dernière requête : un composant ajouté après
un autre peut s'en servir dans ses propres `Start` et `Stop`. Un
composant n'implémente que les méthodes dont il a besoin ; un `Start` qui
renvoie une erreur arrête le démarrage, et les composants déjà démarrés
sont arrêtés.

## Partager des valeurs : Provide et Need

`a.Provide` partage une valeur avec le reste du câblage, et `a.Need` la
retrouve par son type :

<<< @/code/examples/app/main.go#need

`a.Need[*Catalog]()` renvoie la valeur donnée à `a.Provide(catalog)`.
Quand personne ne l'a fournie, l'application ne démarre pas, et l'erreur
nomme le type :

```text
wiring: app: no value of type *main.Catalog was provided
```

Provide et Need ne servent que pendant le câblage : une fois que
l'application sert, les valeurs sont des variables ordinaires de vos
handlers. Aucun conteneur n'est consulté à chaque requête.

## Les modules

Un **module** est une fonctionnalité qu'on active en une ligne : les
évènements en temps réel, l'envoi d'emails, les tâches en arrière-plan,
l'envoi de fichiers… `a.Install(sse.Module())` lit la configuration du
module et enregistre ses routes et ses composants ; le module fournit
ensuite ses valeurs à `a.Need`, comme `*sse.Hub` ci-dessus.
`tenon add <module>` écrit cette ligne pour vous, avec les clés de
configuration du module, en commentaire, dans `config/application.yaml`. La
[référence des modules](../reference/modules) les liste toutes.

## La santé

Tenon sert deux adresses sur un **port de gestion** à part
(`management.addr`, `localhost:9090` par défaut), à l'écart du trafic de
l'application :

| Adresse | Répond 200 quand |
| --- | --- |
| `/livez` | le processus tourne |
| `/readyz` | toutes les vérifications de santé passent, et l'application n'est pas en train de s'arrêter |

Un composant participe à `/readyz` en implémentant `CheckHealth` :

<<< @/code/examples/app/main.go#health

Tant qu'une vérification échoue, `/readyz` répond 503 : un répartiteur
de charge ou Kubernetes cesse alors d'envoyer des requêtes à cette
instance.

```json
{"status":"down","checks":[{"name":"catalog","status":"down"},{"name":"tls","status":"up"}]}
```

La réponse donne le nom et l'état de chaque vérification, pas son
erreur : la raison (« the catalog is empty ») va dans les journaux, où les
personnes qui exploitent l'application peuvent la lire, et pas à
quiconque appelle le port.

Le port de gestion écoute sur `localhost:9090` par défaut, hors de portée
des autres machines. Pour des sondes qui viennent d'en dehors de l'hôte,
comme celles de Kubernetes, réglez `management.addr: ":9090"`, et gardez
ce port hors du réseau public.

## L'arrêt

Sur `SIGTERM`, Tenon :

1. passe `/readyz` au rouge, pour que plus aucun trafic n'arrive ;
2. attend `server.shutdown.drain-delay` (0 par défaut ; quelques secondes
   derrière un répartiteur de charge, le temps qu'il le remarque) ;
3. lance les fonctions données à `a.OnShutdown`, qui terminent les
   réponses longues comme les flux d'évènements ;
4. attend les requêtes en cours, jusqu'à `server.shutdown.timeout`
   (30 s) ;
5. appelle `Stop` sur les composants, dans l'ordre inverse.

## Code complet

::: details main.go
<<< @/code/examples/app/main.go
:::
