# Pushing with itos

Read before you push.

## The gates run themselves

- The hooks run the checks when you commit and push, and CI runs them again.
  Don't run them by hand first: commit, then read what they report.
- When one fails, read its output and fix that cause. Don't rerun the whole
  suite to see the failure a second time.
- Run yourself only what no gate runs: the tests your change reaches beyond
  what its commits name, and whatever the repository's instructions list.

## Push

- Push with `itos push`, every time. It rebases onto the upstream first, then
  pushes in a separate step, and it never forces. If the rebase stops,
  resolve it, check that `git rebase --continue` succeeded, then `itos push`
  again.
- Under trunk, plain push follows the configured upstream. When its branch
  name differs, it warns with the local branch and destination, then rebases
  and pushes HEAD there. With no upstream it refuses before fetching or
  rebasing, printing `itos push --to <branch>` for the current branch's name.
  Use `--to <branch>` to rebase and land HEAD on an explicitly named remote
  branch through the same hooks and CI watch, publishing only HEAD and preserving
  main when checked out in another worktree, without setting an upstream.
  Ordinary rebase settings, including `rebase.updateRefs`, still apply to
  unchecked-out branches. Main is never inferred. After a stopped
  rebase, finish it and repeat the same `--to` command. `itos push --ref main`
  still pushes local main, not the checked-out topic. `--to` is for trunk
  alone; PR/item and registry routing keeps its configured destinations.
- An item's branch that main has moved past (a conflict GitHub cannot rebase,
  or a branch missing what main gained) is brought up with `itos push
  --onto-main`, under `push.mode: pr`: the one rewrite, of that branch alone.
  It keeps any commit the remote's branch has that yours lacks, rebases onto
  main and pushes with a lease on the head it fetched, so a push someone made
  meanwhile is left as it is. If its rebase stops, resolve it, check that
  `git rebase --continue` succeeded, then `itos push --onto-main` again, not
  `itos push`.
- Where the config watches CI, `itos push` waits for the run of the commit it
  pushed and exits 0 when it passed, 1 when it failed. Run it in the
  background and watch its output; don't poll it. `itos ci watch [<sha>]`
  waits for any commit's run.
- A red run: read its log, fix the cause with a commit of the right type, and
  push again until it is green.
