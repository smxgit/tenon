# Les modules

Un **module** est une fonctionnalité qu'on branche avec une ligne de la
fonction de câblage : les mails, les tâches de fond, les passkeys, un
pilote de base de données. Certains sont intégrés et ne prennent que des
clés (`server`, `log`, `security`) ; les autres s'ajoutent avec
`tenon add`.

## Les lister

```sh
go tool tenon add --list
```

```text
messaging
  mail          Sends e-mail: one wiring line, templates with ready-made blocks, and every message captured in the Dev UI while developing.

ops
  jobs          Runs background work: jobs persisted in the application's SQL database, retried with growing delays, and cron schedules that run each slot once across instances.
  log           Sets the structured logs: minimum level and format. (built in)
…
```

`go tool tenon add --info jobs` dit tout d'un module : ce qu'il fait, sa
ligne de câblage, chaque clé de configuration avec son type et sa valeur
par défaut, et un exemple. La [référence des modules](../reference/modules)
donne la même chose pour tous.

## En ajouter un

```sh
go tool tenon add jobs
```

`tenon add` montre la modification sous forme de diff et demande avant
d'écrire (`--yes` applique sans demander, pour un script). Pour `jobs`,
le diff contient :

- la ligne de câblage et son import :

  ```go
  db := a.Database(sqlite.Driver())
  a.Install(jobs.Module(db))
  ```

- chaque clé du module dans `config/application.yaml`, en commentaire,
  avec sa valeur par défaut et sa description : décommentez celles que
  vous changez ;
- pour `jobs` et `sse-relay`, qui gardent leur état dans votre base, la
  migration de leurs tables, un fichier par base.

Un module qui a besoin d'une base se place après `a.Database` ; un
module qui en demande un autre (`sse-relay` demande `sse`) l'ajoute
aussi. On peut en ajouter plusieurs à la fois : `tenon add mail jobs`.

::: warning ErrorView
`tenon add` place sa ligne avant une ligne `a.Router().ErrorView(...)` de
la fonction de câblage. Un module qui déclare des routes fait alors
paniquer l'application au démarrage (« call ErrorView before declaring
routes ») : remontez la ligne `ErrorView` au-dessus de celle du module.
:::

## En retirer un

Supprimez sa ligne dans la fonction de câblage, et ses clés. Un module
n'écrit nulle part ailleurs, sauf les migrations de `jobs` et
`sse-relay` : pour supprimer leurs tables, ajoutez une migration qui le
fait.
