# 0011. Push a session's memories to a named branch of the store

- Status: Accepted
- Date: 2026-12-08

## Context

[0006](0006-sync-memories-through-a-git-checkout.md) has every machine
push the merged result of a sync to the store's default branch, and
every other machine take it in at its next sync. That suits machines a
person works on and trusts.

A session that runs unattended, in a short-lived container, is not
such a machine. What it learned should reach the store, so that it is
not lost when the container goes, but a person should read it before
the other machines take it in. The forge in front of the store can
enforce this by accepting a push from a session on a branch of its own
only.

A checkout on such a branch already pushes there, since a sync pushes
to the branch it is on. It never takes in what the default branch
gained, and a sync interrupted halfway recovers onto the default branch
when both are local, then fails to push.

## Decision

A machine may name the one branch of the store it pushes to, with
`GELLEE_MEMORIES_BRANCH` or `--branch`. With a branch named:

- the checkout is kept on that branch, created from the remote's branch
  of that name when there is one, else from the remote's default
  branch;
- a sync merges the remote's branch and then the remote's default
  branch, with the conflict handling of every other merge, and pushes
  to the named branch only;
- recovery after an interrupted sync returns to the named branch.

`/memories` lists the store's branches other than the default, shows
each one's changes against it, merges one into the default branch on a
person's yes, and deletes it on the remote on a second yes.

Without a branch named, a machine syncs as 0006 describes.

## Consequences

A session's memories are kept from the moment it syncs, and reach the
other machines only through a merge a person made. A session still
starts with everything the default branch held at its last sync.

Each session leaves a branch in the store until someone reviews it.
Two sessions on one branch merge each other's work as two machines do
on the default branch. The skill's review step is plain git on the
checkout; the binary gains no merge command for it.
