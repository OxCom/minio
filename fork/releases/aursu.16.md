Security and data release: no internode token in audit logs, force-delete needs its own permission, no data lost by lifecycle, decommission or multi-pool overwrites

aursu.15 plus the following. **Every deployment should upgrade, and multi-pool deployments especially.** Read "Changes you may notice" if you use `mc rm --force`, and "Upgrade notes" if you keep audit logs or drain pools.

**Security**

These were fixed, or partly fixed, in the closed MinIO AIStor and are open in upstream MinIO and in aursu.15. There is no public advisory for them.

- **Audit logs held the internode token** (#216). The servers of a cluster connect to each other over websocket routes, and those routes were audited like admin calls. When such a connection closed, for example at a node restart, the audit record copied the request headers. Those headers include `Authorization: Bearer <token>`. The token is signed with the root secret and stays valid for 100 years, and each server's internal storage API accepts it. Measured on aursu.15: a token taken from the audit log read a private object's data from another node, after the node that issued it had restarted. The same records also held:
  - the signature of presigned URLs;
  - `X-Amz-Security-Token`;
  - the SSE-C key headers;
  - identity tokens, OAuth access tokens and LDAP passwords sent in an STS query.

  Audit records now redact these in the same way `mc admin trace` does since aursu.15: `*REDACTED*`, and an `Authorization` header keeps only its scheme, access key and signed header names. AIStor fixed the token part in RELEASE.2026-05-04 (#216, #229).
- **Force-delete ignored a user's delete restrictions** (#217). A delete with `x-minio-force-delete: true` (`mc rm --force --purge`) removes every version of a key and every key under `<key>/`, but it checked only `s3:DeleteObject` on the key. Measured on aursu.15:
  - a user whose policy denied `s3:DeleteObjectVersion` erased every version of a key;
  - a user whose policy denied `<bucket>/protected/*` erased every key under `protected/`, in versioned and unversioned buckets alike;
  - a `versionId` sent with the header was ignored, and every version went.

  Force-delete of an object now needs its own action, `s3:ForceDeleteObject`, as force-delete of a bucket needs `s3:ForceDeleteBucket`, and it is checked on the keys under the name as well: a deny on `<key>/*`, or a permission granted on the single key only, refuses it, whether or not the name ends with `/` (#217, #232, #236). A force-delete of `<key>/` is checked on `<key>` too when an object `<key>` exists, since it removes that object with the keys under it (#239, #240). Together with a `versionId`, it is refused with 400 `InvalidArgument`. The action is defined in [aursu/minio-pkg](https://github.com/aursu/minio-pkg) `v3.1.3-aursu.2`, which replaces `minio/pkg` in this release. AIStor changed the `versionId` case in RELEASE.2026-07-24; the new permission exists only in this fork.
- **Account info showed another bucket's prefix names** (#218). The account info admin API with `prefix-usage=true` cached a single value for all buckets. A user could see the prefix names and their usage for a bucket they have no access to. Each bucket now has its own cached value. Neither `mc` nor the console sends this option. AIStor removed the option in RELEASE.2026-07-24.

Also fixed, in this fork only:

- **A missing or empty root credential file started the server with `minioadmin`/`minioadmin`** (#240). `MINIO_ROOT_USER_FILE` and `MINIO_ROOT_PASSWORD_FILE` (and the old `MINIO_ACCESS_KEY_FILE`, `MINIO_SECRET_KEY_FILE`) name files holding the root credentials. When such a file was not there, for example because of a mistyped path or a secret that was not mounted, or when it was empty, the server ignored it. With no other credentials set, it then started with the default credentials and printed only a warning. Now an empty credential file stops the server. A missing one stops it when no other root credentials are set. The release image names `access_key` and `secret_key` by default, so a missing file alone is not an error.

**Fixes: data lost or wrong**

- **In a cluster with several pools, an overwrite could go to another pool** (#219). Since upstream RELEASE.2025-07-23, a new version of an existing key was placed by free space, like a new key. The versions of one key then spread over the pools. Measured on aursu.15 with 20 overwrites: the key was held by both pools. `mc rm` wrote a delete marker in each pool, and removing the newest marker did not bring the object back. An existing key now stays in the pool that holds it. If that pool has no room, the write fails with 507, as a full cluster does.
- **Key rotation changed the versions it re-encrypted** (#220). A key rotation batch job dropped each version's tags and `Expires`, and gave it the current time as its modification time. An old version under a delete marker moved above it, so a deleted object became readable again. Rotation now changes only the encryption key. AIStor fixed this in RELEASE.2026-05-04.
- **A key rotation job built from the generated template rotated every object** (#238). The template that `mc batch generate <alias> keyrotate` prints names the key filter `kmskey` and gives ages in days (`7d`). The server read only `kmskeyid` and Go durations (`168h`). With `7d` the job was refused; with `kmskey` alone the filter was dropped without an error, and the job re-encrypted every object it matched instead of only those under the named key. Both forms are now accepted.
- **Batch replication from a remote source copied the objects its filter excluded** (#221). The tag and metadata filters were inverted: matching objects were skipped and the others were copied. AIStor fixed this in RELEASE.2025-12-20.
- **A replication rule with several tags replicated objects that had only one of them** (#222). An `And` filter now requires every tag, as S3 and lifecycle filters do. AIStor fixed this in RELEASE.2026-03-12.
- **Lifecycle "expire all versions" could delete a version written after the decision** (#223, #229, #232). Before it deletes every version of a key, the server now checks the newest version, across all pools, against the current lifecycle configuration. It waits when a pool cannot be read, and it locks the key in every pool and erasure set, so a write landing between the check and the delete is not lost (#235). A batch expiry now takes the same lock, so it does not delete the data of a write in progress (#239). AIStor fixed the re-check in RELEASE.2026-06-06.
- **Deleting a key also deleted the keys nested under its name** (#231, #234). S3 allows a key `k` next to keys under `k/`. Lifecycle "expire all versions", batch expire and the internal clean-up of a moved key removed the whole `k/` tree with `k`, in every pool. They now remove `k` only. If a drive cannot read the directory of `k`, the delete fails there instead of removing the directory whole (#239).
- **Decommission lost data in two more ways** (#230, #231, #233):
  - A key overwritten while its pool was being drained: the new copy went to another pool, and the drain later moved the old copy over it. Measured on aursu.15: all 100 overwrites made during a drain were reverted. The drain now keeps the newer copy, also for versions whose data is in a remote tier.
  - Keys nested under another key's name (`k/child` under `k`): listings do not show them, the drain never moved them, and its clean-up of `k` deleted them. Measured on aursu.15: all 200 were lost, and the drain still reported "Complete". The drain now moves them.

  Rebalance moves data the same way and has the same fixes.
- **Decommission and rebalance used the lifecycle configuration as it was when they started** (#224). Versions that a later-removed rule would have expired were not moved, and were lost with the drained pool. Measured on aursu.15: a rule was removed two seconds after the decommission started, and of the 2000 objects it had covered, 1013 and 1015 were lost in two runs. Each version is now evaluated against the current configuration. AIStor fixed this in RELEASE.2025-12-20.
- **`GET` and `HEAD` with `partNumber` returned another part** (#225, #229). This happened when a multipart object's part numbers had gaps, for example parts 1, 3 and 5. The server took the N-th stored part instead of part N, and returned it with status 206 and a valid-looking `Content-Range`. Measured on aursu.15: `partNumber=3` returned part 5. With SSE-C, the per-part checksum was taken the same wrong way; it is fixed too. AIStor fixed the part lookup in RELEASE.2025-12-20.

**Changes you may notice**

- `mc rm --force --purge` on objects needs `s3:ForceDeleteObject` (#217), on the key and on the keys under it (#232). Root and the built-in `readwrite` and `consoleAdmin` policies (`s3:*`) have it. A custom policy that lists its actions must add it. A force-delete with a version ID is refused with 400 `InvalidArgument`.
- An overwrite of an existing key returns 507 when the pool that holds the key is full, even if another pool has room (#219). Before, the write went to the other pool.
- `GET` or `HEAD` with `partNumber=1` on an object whose part numbers start above 1 returns 416 `InvalidPartNumber` (#225). Before, it returned the first stored part.
- Audit records show `*REDACTED*` where they showed signatures, tokens and SSE-C keys (#216).
- A container of the release image started with no root credentials at all no longer runs with `minioadmin`/`minioadmin`: it stops, naming the credential files it did not find. Set `MINIO_ROOT_USER` and `MINIO_ROOT_PASSWORD`, or the files (#240).
- The bundled `mc` (aursu/mc `RELEASE.2026-12-11T18-12-32Z.aursu.8`) and the console are those of aursu.15.

**Upgrade notes**

- **Audit logs written by earlier releases may hold the internode token** (#216). Anyone who can read them can call the internal storage API of every server of the cluster; on aursu.15 that read a private object's data. Only a new root secret makes the token invalid. If such logs reached a place with wider access than the cluster's administrators, rotate the root credentials, and delete or restrict the old records.
- **Custom policies:** add `s3:ForceDeleteObject` where users should keep `mc rm --force --purge` (#217).
- **Upgrade every server before you drain or rebalance a pool** (#231). A server without this release walks and cleans up its drives the old way, so nested keys on its drives can still be lost.
- **Keys nested under an object stored in the old `xl.json` format**, written by MinIO releases before 2020, are not moved by a drain: they stay on the drained pool (#234).
- **After a decommission completes, restart without the drained pool before you switch its servers off** (#235). Until that restart, lifecycle "expire all versions" and batch expire wait for the drained pool's lock and fail, and so does a further drain or rebalance when it moves a delete marker or a version whose data is in a remote tier (#239).
- **Damage done by earlier releases is not repaired:**
  - keys whose versions are already spread over pools stay spread, and new versions go to the pool of the newest one (#219);
  - tags and `Expires` lost in a key rotation stay lost, and an object that came back through a rotation stays readable until it is deleted again (#220);
  - objects copied or replicated by a wrong filter stay on the target (#221, #222);
  - overwrites reverted, and nested keys lost, by an earlier decommission or rebalance stay so (#230, #231).
