@phase-1
Feature: Live scenarios only move, by a rule itos ships
  Outside the commit types that change behaviour (feat and fix here), a commit
  may move scenarios between feature files but not change, add or lose a live
  one, save one it retires by name: a scenario is the specification, and one changed to fit the code no
  longer checks anything. This repository enforced it with a script of its
  own, scenario-moves.ts, which hardcoded feat and fix and which no consumer
  had. itos ships the rule as a built-in range check of a Gherkin kind,
  { name, builtin: moves, except_types }, so the commit-msg hook judges the
  staged feature files and verify each commit of a range, skipping the types
  except_types names, and as a command, itos tests moves <kind>, which judges
  the staged files by hand. A rename the project allows is listed in the
  check's allowed_renames, by ID and new name. Comment lines are never
  compared, so a scenario's reason may be written beside it in any commit.

  Background:
    Given a repository whose ledger has the task "T-001"
    And the committed feature file "a.feature" with the live scenario "@ID-A-01"
    And the kind's range check is the built-in moves rule, except for "feat, fix"

  @ID-MOVES-01 @slice-23
  Scenario: The commit-msg hook rejects a test commit that changes a live scenario's steps
    Given a change to the steps of the scenario "@ID-A-01" is staged
    When the commit-msg hook checks the message:
      """
      test: tidy the scenario

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  @ID-MOVES-02 @slice-23
  Scenario: The commit-msg hook leaves a type except_types names to its own rules
    Given a change to the steps of the scenario "@ID-A-01" is staged
    When the commit-msg hook checks the message "feat: change what the scenario checks"
    Then itos exits with code 0

  @ID-MOVES-03 @slice-23
  Scenario: A test commit may move a live scenario to another feature file unchanged
    Given the scenario "@ID-A-01" is staged moved to "b.feature"
    When the commit-msg hook checks the message:
      """
      test: move the scenario

      Task: T-001
      """
    Then itos exits with code 0

  @ID-MOVES-04 @slice-23
  Scenario: A rename allowed_renames lists passes outside feat and fix
    Given the moves rule allows renaming "ID-A-01" to "Opens again"
    And the scenario "@ID-A-01" is staged renamed to "Opens again"
    When the commit-msg hook checks the message:
      """
      test: rename the scenario

      Task: T-001
      """
    Then itos exits with code 0

  # verify judges each commit against its parent, skipping except_types: the
  # Background's feature file was committed as a feat, which adds its live
  # scenario, and the test commit names T-001, so only the moves rule can
  # reject the range.
  @ID-MOVES-05 @slice-23
  Scenario: verify rejects a commit of the range that changed a live scenario outside except_types
    Given the commit "test: tidy the scenario" naming the task "T-001" and changing the steps of the scenario "@ID-A-01" on top of it
    When itos verifies the commits after the first
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  @ID-MOVES-06 @slice-23
  Scenario: itos tests moves judges the staged feature files by hand
    Given a change to the steps of the scenario "@ID-A-01" is staged
    When itos checks the staged moves of the kind "scenario"
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  # Issue #43 (2026-10-10, from go-template-itos; v8, the user's call
  # 2026-10-10): the rule refused a test commit whose only change was the
  # free text under Feature:, as "changes the header or Background", so only a
  # feat or a fix could reword it, and those need a Scenarios: footer a
  # rewording cannot honestly fill. The description is prose a reader sees;
  # no scenario checks it. A change confined to it (the feature's name, its
  # tags and its Background unchanged) is a move, judged as any commit outside
  # except_types is: so a test or docs commit may make it. Renaming the
  # feature or changing its Background stays refused; 09 and 10 hold before
  # the work too.
  @ID-MOVES-07 @slice-125
  Scenario: A test commit may reword a feature's description
    Given a change to the description of the feature in "a.feature" is staged
    When the commit-msg hook checks the message:
      """
      test: reword the feature's description

      Task: T-001
      """
    Then itos exits with code 0

  @ID-MOVES-08 @slice-125
  Scenario: A docs commit may reword a feature's description
    Given a change to the description of the feature in "a.feature" is staged
    When the commit-msg hook checks the message "docs: reword the feature's description"
    Then itos exits with code 0

  @ID-MOVES-09 @slice-125
  Scenario: A test commit that renames the feature is still refused
    Given a change to the name of the feature in "a.feature" is staged
    When the commit-msg hook checks the message:
      """
      test: rename the feature

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "changes the header or Background of"

  @ID-MOVES-10 @slice-125
  Scenario: A test commit that rewords the description and changes the Background is still refused
    Given a change to the description of the feature in "a.feature" is staged
    And a change to the Background of the feature in "a.feature" is staged
    When the commit-msg hook checks the message:
      """
      test: reword and change the setup

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "changes the header or Background of"

  # Slice 134 (issue #55 and its comment; the user's call, 2026-10-12). A
  # scenario going live outside except_types, a wip one losing its @wip or a
  # new live one, was refused as "changes the live scenario", which misnames
  # it, and left no honest way to describe behaviour the code already has, or
  # to land a perf or refactor task's guard scenarios before the change they
  # guard. Now a commit of any type may bring a scenario live when the kind's
  # footer (Scenarios: here) names it and the commit touches none of the moves
  # rule's code, a list of paths (globs, or a $path_set as commits.scopes
  # takes them): a guard goes live on the old code, then the change runs under
  # it. Without code the rule cannot tell, so going live stays feat's and
  # fix's, as before. A live scenario still never changes outside them, named
  # or not; 16 holds before the work.
  @ID-MOVES-11 @slice-134
  Scenario: A test commit that brings a wip scenario live unnamed is refused, saying it brings it live
    Given the moves rule's code is "src/**"
    And the committed feature file "c.feature" with the wip scenario "@ID-C-01"
    And the scenario "@ID-C-01" is staged live
    When the commit-msg hook checks the message:
      """
      test: bring the scenario live

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "brings the scenario ID-C-01 live"
    And its output does not say "changes the live scenario"

  @ID-MOVES-12 @slice-134
  Scenario: A test commit brings a wip scenario live when Scenarios: names it and it touches no code
    Given the moves rule's code is "src/**"
    And the committed feature file "c.feature" with the wip scenario "@ID-C-01"
    And the scenario "@ID-C-01" is staged live
    When the commit-msg hook checks the message:
      """
      test: describe what the code already does

      Task: T-001
      Scenarios: @ID-C-01
      """
    Then itos exits with code 0

  @ID-MOVES-13 @slice-134
  Scenario: A named scenario going live is refused when the same commit changes the code under test
    Given the moves rule's code is "src/**"
    And the committed feature file "c.feature" with the wip scenario "@ID-C-01"
    And the scenario "@ID-C-01" is staged live
    And a change to "src/app.go" is staged
    When the commit-msg hook checks the message:
      """
      test: describe what the code does now

      Task: T-001
      Scenarios: @ID-C-01
      """
    Then itos exits with code 1
    And its output says "brings the scenario ID-C-01 live"
    And its output says "src/app.go"

  @ID-MOVES-14 @slice-134
  Scenario: A test commit adds a new live guard scenario it names, before the change it guards
    Given the moves rule's code is "src/**"
    And a new live scenario "@ID-A-02" is staged in "a.feature"
    When the commit-msg hook checks the message:
      """
      test: guard the totals before making them faster

      Task: T-001
      Scenarios: @ID-A-02
      """
    Then itos exits with code 0

  @ID-MOVES-15 @slice-134
  Scenario: Without the moves rule's code, a named scenario going live outside feat and fix stays refused
    Given the committed feature file "c.feature" with the wip scenario "@ID-C-01"
    And the scenario "@ID-C-01" is staged live
    When the commit-msg hook checks the message:
      """
      test: describe what the code already does

      Task: T-001
      Scenarios: @ID-C-01
      """
    Then itos exits with code 1
    And its output says "brings the scenario ID-C-01 live"
    And its output says "code"

  @ID-MOVES-16 @slice-134
  Scenario: Naming a live scenario in Scenarios: does not let a test commit change it
    Given the moves rule's code is "src/**"
    And a change to the steps of the scenario "@ID-A-01" is staged
    When the commit-msg hook checks the message:
      """
      test: tidy the scenario

      Task: T-001
      Scenarios: @ID-A-01
      """
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  # Bug 108 (found by slice 134's agent, 2026-10-12; the user's call). On a
  # Gherkin kind a live scenario that gained @wip passed the rule, while a
  # command kind refused the same change. Turning a scenario wip takes it out
  # of every run, so it weakens what the scenario guards as surely as changing
  # its steps. Outside except_types it is refused, named for what it does; a
  # type except_types names may still do it (18 holds before the fix).
  @ID-MOVES-17 @bug-108
  Scenario: The commit-msg hook rejects a test commit that turns a live scenario wip
    Given the scenario "@ID-A-01" is staged wip
    When the commit-msg hook checks the message:
      """
      test: set the scenario aside

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "turns the live scenario ID-A-01 wip"

  # An ignored line at column one must not change the surviving ID line's
  # two-space indentation, in either direction (slice 228 diff review).
  @ID-MOVES-27 @slice-228 @bug-167
  Scenario: Adding an ignored standalone tag with different indentation passes the moves rule
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is staged with the column-one tag "@smoke"
    When itos checks the staged moves of the kind "scenario"
    Then itos exits with code 0
    When the commit-msg hook checks the message:
      """
      test: choose the smoke scenario

      Task: T-001
      """
    Then itos exits with code 0

  @ID-MOVES-28 @slice-228 @bug-167
  Scenario: Removing an ignored standalone tag with different indentation passes the moves rule
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is committed with the column-one tag "@smoke"
    And the scenario "@ID-A-01" is staged without the tag "@smoke"
    When itos checks the staged moves of the kind "scenario"
    Then itos exits with code 0
    When the commit-msg hook checks the message:
      """
      test: leave the smoke set

      Task: T-001
      """
    Then itos exits with code 0

  # Slice 228, issue #307: ignored_tags belongs to the moves comparison
  # alone. A run-selection tag may change without changing the scenario's
  # identity, liveness, name or steps; unlisted tag tokens stay compared.
  @ID-MOVES-20 @slice-228
  Scenario: A test commit may add an explicitly ignored tag to a live scenario
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is staged with the tag "@smoke"
    When the commit-msg hook checks the message:
      """
      test: choose the smoke scenario

      Task: T-001
      """
    Then itos exits with code 0

  @ID-MOVES-21 @slice-228
  Scenario: A test commit may remove an explicitly ignored tag from a live scenario
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is committed with the tag "@smoke"
    And the scenario "@ID-A-01" is staged without the tag "@smoke"
    When the commit-msg hook checks the message:
      """
      test: leave the smoke set

      Task: T-001
      """
    Then itos exits with code 0

  @ID-MOVES-22 @slice-228 @guard
  Scenario: An ignored tag does not allow adding a different tag with the same prefix
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is staged with the tag "@smoke-extra"
    When the commit-msg hook checks the message:
      """
      test: add another run tag

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  @ID-MOVES-23 @slice-228
  Scenario: verify accepts adding an ignored tag in a test commit
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is staged with the tag "@smoke"
    And the commit "test: choose the smoke scenario" naming the task "T-001" on top of it
    When itos verifies the commits after the first
    Then itos exits with code 0

  @ID-MOVES-24 @slice-228
  Scenario: verify accepts removing an ignored tag in a test commit
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is committed with the tag "@smoke"
    And the scenario "@ID-A-01" is staged without the tag "@smoke"
    And the commit "test: leave the smoke set" naming the task "T-001" on top of it
    When itos verifies the commits after the first
    Then itos exits with code 0

  @ID-MOVES-25 @slice-228 @guard
  Scenario: Ignoring a run tag does not hide a change to the scenario's steps
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is staged with the tag "@smoke"
    And a change to the steps of the scenario "@ID-A-01" is staged
    When the commit-msg hook checks the message:
      """
      test: choose smoke and change its steps

      Task: T-001
      """
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  @ID-MOVES-26 @slice-228 @guard
  Scenario: verify refuses an unlisted tag change in a test commit
    Given the moves rule's ignored_tags is "@smoke"
    And the scenario "@ID-A-01" is staged with the tag "@smoke-extra"
    And the commit "test: add another run tag" naming the task "T-001" on top of it
    When itos verifies the commits after the first
    Then itos exits with code 1
    And its output says "changes the live scenario ID-A-01"

  @ID-MOVES-18 @bug-108
  Scenario: A type except_types names may turn a live scenario wip
    Given the scenario "@ID-A-01" is staged wip
    When the commit-msg hook checks the message "feat: set the scenario aside while its behaviour changes"
    Then itos exits with code 0

  @ID-MOVES-19 @bug-108
  Scenario: verify rejects a commit of the range that turned a live scenario wip outside except_types
    Given the commit "test: set the scenario aside" naming the task "T-001" and turning the scenario "@ID-A-01" wip on top of it
    When itos verifies the commits after the first
    Then itos exits with code 1
    And its output says "turns the live scenario ID-A-01 wip"

  # Bug 172 (issue #325, a consumer report): a refactor that removed
  # unreachable code could not remove the live scenarios that described it,
  # since only an exempt type may lose one. A commit of any type may now
  # retire a live scenario by naming it in a footer of its own, one line per
  # scenario, `Retires: <ID> <why>`: the replacement IDs, or why the behaviour
  # is gone. Exactly the losses named with a reason pass; every other loss is
  # still refused by ID. A retirement is read from the commit's message, and
  # needs no config. It allows a loss alone: a named scenario may not be
  # changed or turned wip.
  @ID-MOVES-29 @bug-172
  Scenario: A chore commit may remove a live scenario that Retires: names with why
    Given the scenario "@ID-A-01" is staged removed
    When the commit-msg hook checks the message:
      """
      chore: remove the launcher nothing reaches

      Task: T-001
      Retires: @ID-A-01 no product path starts the launcher
      """
    Then itos exits with code 0

  @ID-MOVES-30 @bug-172
  Scenario: verify accepts a commit of the range that retires a scenario it names
    Given the scenario "@ID-A-01" is staged removed
    And the commit "refactor: drop the launcher\n\nTask: T-001\nRetires: @ID-A-01 no product path starts it\n" on top of it, its backslash escapes read as Go's
    When itos verifies the commits after the first
    Then itos exits with code 0

  @ID-MOVES-31 @bug-172
  Scenario: The commit-msg hook reports only the lost scenario that Retires: does not name
    Given the committed feature file "b.feature" with the live scenario "@ID-A-02"
    And the scenario "@ID-A-01" is staged removed
    And the scenario "@ID-A-02" is staged removed
    When the commit-msg hook checks the message:
      """
      chore: remove the launcher nothing reaches

      Task: T-001
      Retires: @ID-A-01 no product path starts the launcher
      """
    Then itos exits with code 1
    And its output says "loses the scenario ID-A-02"
    And its output does not say "loses the scenario ID-A-01"

  @ID-MOVES-32 @bug-172
  Scenario: verify reports only the lost scenario that Retires: does not name
    Given the committed feature file "b.feature" with the live scenario "@ID-A-02"
    And the scenario "@ID-A-01" is staged removed
    And the scenario "@ID-A-02" is staged removed
    And the commit "chore: drop the launcher\n\nTask: T-001\nRetires: @ID-A-01 no product path starts it\n" on top of it, its backslash escapes read as Go's
    When itos verifies the commits after the first
    Then itos exits with code 1
    And its output says "loses the scenario ID-A-02"
    And its output does not say "loses the scenario ID-A-01"

  @ID-MOVES-33 @bug-172
  Scenario: A scenario that Retires: names without saying why is not retired
    Given the scenario "@ID-A-01" is staged removed
    When the commit-msg hook checks the message:
      """
      chore: remove the launcher nothing reaches

      Task: T-001
      Retires: @ID-A-01
      """
    Then itos exits with code 1
    And its output says "loses the scenario ID-A-01"
    And its output says "without saying why"
