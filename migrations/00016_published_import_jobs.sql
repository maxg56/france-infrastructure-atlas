-- +goose Up
-- Historique des imports réussis des Datasets validés, pour le contrôle
-- statistique des imports (analyse qualite_imports, ticket #28). Chaque ligne
-- est un import qui a publié une version : ses compteurs sont complets. Un
-- import échoué (dont un refus par la règle de baisse de volume) ne publie
-- rien et ses compteurs s'arrêtent à l'étape qui a échoué : il n'y figure pas.
-- Seules les colonnes utiles au calcul sont exposées (ni messages d'erreur,
-- ni identifiants de version) ; la vue s'exécute avec les droits de son
-- propriétaire, si bien que le module n'a aucun droit sur import_jobs.
CREATE VIEW published_import_jobs AS
SELECT j.id, j.dataset_id, j.started_at, j.finished_at,
       j.imported, j.rejected, j.repaired, j.skipped
FROM import_jobs j
JOIN datasets d ON d.id = j.dataset_id
WHERE d.validation_status = 'approved'
  AND j.status = 'succeeded';

GRANT SELECT ON published_import_jobs TO atlas_analytics_ro;

-- +goose Down
DROP VIEW published_import_jobs;
