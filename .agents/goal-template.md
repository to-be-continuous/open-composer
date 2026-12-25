# `/goal` Templates — open-composer

Copie l’un des templates ci-dessous avant de lancer un `/goal` long pour limiter la dérive de contexte et garder la validation déterministe.

---

## 1. `/goal` batch (plusieurs issues)

```markdown
/goal Traite les issues ouvertes ciblées : <liste d'IDs ou label, max 5>.

Périmètre & délégation :
- Lis `AGENTS.md` et `.agents/subagent-common.md` avant toute action.
- Vérifie `agent-state/issues.json` pour éviter les doublons.
- 1 branche + 1 worktree (`./scripts/new-worktree.sh`) + 1 sous-agent par issue (max 5 en parallèle).
- Ne modifie pas les mêmes fichiers dans deux sous-agents simultanés.

Garde-fous :
- Aucun push direct sur `main`.
- Aucun auto-merge : ouvre une PR/MR par issue (en *draft* si bloqué).
- Stoppe une issue après 3 échecs consécutifs sur la même erreur et documente le blocage.

Critères de fin :
- `./scripts/verify.sh` retourne `PASS` sur chaque branche.
- `lefthook run pre-commit` passe sans erreur.

Rapport final attendu :
Tableau concis : `Issue | Branche | PR/MR | Verify | Risques / Blocages`.
```

---

## 2. `/goal` ciblé (une seule tâche ou refacto)

```markdown
/goal <objectif précis en 1 phrase>.

Contexte :
- Fichiers / modules concernés : <chemins>.
- Hors périmètre : <ce qu'il ne faut PAS modifier>.

Contraintes :
- Travaille sur la branche dédiée `<feat/fix/...>` (pas de push direct sur `main`).
- Suis les règles de `AGENTS.md`.
- Stoppe après 3 échecs consécutifs sur la même erreur et explique le blocage.

Critères de fin :
- <critère vérifiable 1>
- <critère vérifiable 2>
- `./scripts/verify.sh` retourne `PASS`.
```
