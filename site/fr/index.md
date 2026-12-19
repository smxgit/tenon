---
layout: home

hero:
  name: Tenon
  text: Des applications web en Go, sûres par défaut
  tagline: Des pages HTML avec templ et htmx, des API JSON, une base de données, du temps réel et des tâches de fond. Un seul binaire à déployer, sans magie.
  image:
    src: /favicon.svg
    alt: Tenon
  actions:
    - theme: brand
      text: Bien démarrer
      link: /fr/guide/introduction
    - theme: alt
      text: Démarrage rapide
      link: /fr/guide/quick-start
    - theme: alt
      text: Tutoriel
      link: /fr/tutorial/
    - theme: alt
      text: GitHub
      link: https://github.com/smxgit/tenon

features:
  - icon: 🧩
    title: Des handlers typés
    details: Un handler est une fonction qui reçoit son entrée et rend sa sortie. Tenon lit le formulaire ou le JSON, et écrit la page ou la réponse.
  - icon: ⚡
    title: templ et htmx
    details: Des pages vérifiées par le compilateur, et des morceaux de page qui se mettent à jour sans écrire de JavaScript.
  - icon: 🔒
    title: Sûr par défaut
    details: Protection CSRF, Content-Security-Policy stricte, sessions sûres et une règle d'accès sur chaque page, actives dès la première ligne ; connexions ralenties contre les essais de mots de passe.
  - icon: 🗄️
    title: Du SQL sans surprise
    details: PostgreSQL, MySQL ou SQLite, avec des migrations et des repositories écrits pour vous, en Go lisible.
  - icon: 📡
    title: Temps réel et tâches
    details: Mettre à jour les pages ouvertes, envoyer des mails, faire travailler l'application en arrière-plan, recevoir des fichiers.
  - icon: 📦
    title: Un seul binaire
    details: L'application, ses pages, ses fichiers et sa configuration dans un seul programme, avec sondes de santé, TLS et versions signées.
---
