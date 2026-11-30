# Programs an app downloads

Status: Draft (2026-11-30). After [hi_app_build.md](../approved/hi_app_build.md).

Dependencies: [hi_app_build.md](../approved/hi_app_build.md) (the build,
where downloads are fetched), [hi_watch.md](../approved/hi_watch.md)
(bills of materials, advisories, the weekly look),
[hi_bun.md](../approved/hi_bun.md) (the dependency review).

## Goal

Some apps need programs no lockfile pins: a database server, a storage
server, a command-line tool, a model file. Their run targets fetch them
with `curl`, or a package fetches one when it first runs
(`mongodb-memory-server` fetches `mongod`). Today hi doesn't know they
exist:

- **They aren't in the bill of materials**, so no advisory is checked
  against them. A database server pinned at a version with a known,
  exploited flaw goes unnoticed.
- **Nothing checks what was fetched.** A changed file at the same address
  is run as it is.
- **They come from the network at every build**, or at every start
  before [hi_app_build.md](../approved/hi_app_build.md).
- **The weekly look doesn't see them**, so one replaced while the app ran
  is invisible too.

After this, the project lists them, hi fetches and checks them, the bill
lists them, and the weekly look checks they're unchanged.

## The design

### The list, in the project

`.hi5/downloads.json`, beside `.hi5/adopted.json`:

```jsonc
{
  "downloads": [
    {
      "name": "seaweedfs",
      "version": "4.48",
      "url": "https://github.com/seaweedfs/seaweedfs/releases/download/4.48/linux_amd64.tar.gz",
      "sha256": "3f1c…",
      "files": { "weed": "bin/weed" },          // in the archive → under the downloads folder
      "advisories": { "osv": "Go:github.com/seaweedfs/seaweedfs" }
    },
    {
      "name": "mongodb",
      "version": "7.0.14",
      "url": { "amd64": "https://fastdl.mongodb.org/linux/mongodb-linux-x86_64-ubuntu2404-7.0.14.tgz",
               "arm64": "https://fastdl.mongodb.org/linux/mongodb-linux-aarch64-ubuntu2404-7.0.14.tgz" },
      "sha256": { "amd64": "9a0e…", "arm64": "51d2…" },
      "files": { "*/bin/mongod": "bin/mongod" },
      "advisories": { "cpe": "cpe:2.3:a:mongodb:mongodb:7.0.14" }
    }
  ]
}
```

- `url` and `sha256` are one value, or one per machine architecture.
  Only `https`.
- `files` picks what to keep from a `.tar.gz`, `.tgz`, `.tar.xz` or
  `.zip`, with `*` for one folder level; a file that isn't an archive is
  kept whole at the one path given.
- `advisories` says how advisories name it: an OSV package
  (`ecosystem:name`), a CPE, or neither.

### hi fetches them, in the build

- Before `make hi-build`, hi fetches each one, checks its SHA-256, and
  puts its files under `/app/.hi/downloads/` (`HI_DOWNLOADS` names it, so
  the build and the start find `$HI_DOWNLOADS/bin/mongod`). Executables
  stay executable.
- **A wrong checksum fails the build**, naming the download and both
  digests. Nothing half-fetched is kept.
- **A cache by checksum** on the machine (`~/.cache/hi/downloads/<sha256>`),
  shared by the machine's apps: a file is fetched once, and a rebuild
  with the network down still has it. It is safe to share, since the
  name is its own digest.
- A package that fetches its own program is pointed at the listed one
  (for `mongodb-memory-server`, `MONGOMS_SYSTEM_BINARY=$HI_DOWNLOADS/bin/mongod`),
  so it fetches nothing.

### The bill and advisories

- Each download is a component of part `download`: its name, version,
  SHA-256, the address as its distribution, and a purl
  (`pkg:generic/mongodb@7.0.14?download_url=…&checksum=sha256:…`).
- With an `osv` name, it is matched as packages are, KEV and EPSS
  included.
- With only a CPE, or nothing, the bill says so (`hi:uncovered`:
  "download: mongodb 7.0.14 has no advisory source hi reads"). The
  server's weekly line lists such downloads with how long each has been
  pinned ("mongodb 7.0.14, pinned 14 months ago"), so somebody looks.
- A download the build fetched that isn't listed, seen in the build's
  hosts ([hi_app_build.md](../approved/hi_app_build.md), release 2),
  is in the release's result: "the build fetched from
  fastdl.mongodb.org; list it in .hi5/downloads.json".

### The weekly look

Production's folder has each listed file at its path with the digest hi
recorded when it unpacked it. A changed or missing file is an incident:
something replaced a program the app runs.

### Changing the list

- The dependency review covers `.hi5/downloads.json`: what a task adds,
  removes, and moves to another version.
- **A new download needs an owner's yes before the merge**, as a package
  newly allowed to run its install script does: it is new code from
  outside the lockfiles.
- The survey writes the list for an adopted project: each `curl` or
  `wget` of a program in its run target, and each package known to fetch
  one, then removes the fetch from the target.
- The app's rules: a program the app needs is listed, never fetched by a
  Makefile target.

## Releases

1. The list, fetching in the build, the cache, the bill's components,
   OSV matching, the review and the owner's yes, the survey and the
   rules.
2. The weekly look's digests, the weekly line of downloads with no
   advisory source, and "the build fetched from …" against the list.

## Tests

- A listed download is fetched once, checked, unpacked to its paths, and
  executable; a second build takes it from the cache with the network
  off.
- A wrong checksum fails the build and keeps nothing.
- The bill lists it; one with an `osv` name gets its advisories, one
  without is `hi:uncovered`.
- A task that adds a download waits for an owner's yes; one that only
  moves a version is reviewed but doesn't wait.
- Release 2: a replaced file in production's folder is an incident.

## Decisions (proposed)

1. **hi fetches, not the project.** One cache, one check, and the bill
   lists exactly what was fetched.
2. **In the project's repository**, so a download moves with the code
   that needs it, and a release pins it as a lockfile does.
3. **A machine-wide cache by digest**, since the digest makes sharing
   safe.

## Open questions

1. A source of advisories for a download OSV doesn't know (MongoDB's
   server, most vendors' binaries): NVD by CPE (behind since 2024, so not
   used for packages), KEV by vendor and product with no versions (a
   "may apply, check" incident), or only how long it has been pinned.
2. The file: `.hi5/downloads.json`, or a section of a project file hi
   reads for other things too.
3. Should hi tell the lead when a download has a newer version, and from
   where (GitHub's releases, the vendor's list)?

## Not in this

- Services beside the app in their own containers (a database image):
  an app runs one box.
- OS packages (`apt`): the base image has them, through hi's own image.
- Large data files (datasets, model weights) kept outside the build:
  those belong in the app's data, not its code.
