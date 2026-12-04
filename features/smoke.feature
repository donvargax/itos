@phase-1
Feature: itos tests smoke run, the smoke set run through the kind's runner
  itos tests smoke run <kind> runs exactly the smoke set: the kind's run.select
  with the smoke IDs or configured smoke tag as its pattern, and its exit code handed back. Arguments
  for the runner follow the kind's name and are added to the command as
  given, so a person or a ledger check can pass the runner a flag of its own
  (--workers=1 for Playwright); a -- before them is still taken, to pass
  something that looks like itos's own flag, and is not passed on.

  Background:
    Given a repository whose ledger has the task "T-001"
    And a feature file "a.feature" with the live scenario "@ID-A-01"
    And the smoke set lists only "@ID-A-01"
    And "record-run" is a script that records its arguments
    And the kind "scenario" runs a selection as "./record-run {pattern}"

  # Bug 8, issue #3 (character-editor): the arguments after the kind were read
  # only from after a --, so --workers=1 was dropped without a word and the run
  # looked as if it had taken the flag. The reporter's first choice: pass them.
  @ID-SMOKE-01 @bug-8
  Scenario: Runner arguments after the kind reach the runner without a --
    When itos runs "tests smoke run scenario --workers=1"
    Then itos exits with code 0
    And "record-run" was given "--workers=1"

  @ID-SMOKE-02 @bug-8
  Scenario: A -- before the runner arguments is still taken, and not passed on
    When itos runs "tests smoke run scenario -- --workers=1"
    Then itos exits with code 0
    And "record-run" was given "--workers=1"
    And "record-run" was not given "--"

  # Slice 228, issue #103: the tag form selects smoke scenarios without a
  # shared file. It needs no why or more fields. The file form above stays
  # supported; this repository keeps its ledger and its reasons.
  @ID-SMOKE-03 @slice-228
  Scenario: A tag smoke set covers every live file and allows several choices in one file
    Given the scenario "@ID-A-01" is staged with the tag "@smoke"
    And a feature file "b.feature" with the live scenario "@ID-B-01"
    And a new live scenario "@ID-B-02" is staged in "b.feature"
    And the scenario "@ID-B-01" is staged with the tag "@smoke"
    And the scenario "@ID-B-02" is staged with the tag "@smoke"
    And a feature file "c.feature" with the wip scenario "@ID-C-01"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario"
    Then itos exits with code 0

  @ID-SMOKE-04 @slice-228
  Scenario: A live feature file without the configured smoke tag is reported
    Given the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario"
    Then itos exits with code 1
    And its output says "a.feature"
    And its output says "@smoke"

  @ID-SMOKE-05 @slice-228
  Scenario: A smoke tag on a scenario with the configured WIP tag is refused
    Given the scenario "@ID-A-01" is staged with the tag "@smoke"
    And a feature file "b.feature" with the live scenario "@ID-B-01"
    And the scenario "@ID-B-01" is staged with the tag "@pending"
    And the scenario "@ID-B-01" is staged with the tag "@smoke"
    And the kind "scenario" has the wip tag "@pending"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario"
    Then itos exits with code 1
    And its output says "ID-B-01"
    And its output says "@smoke"
    And its output says "@pending"

  @ID-SMOKE-06 @slice-228
  Scenario: The smoke run passes the configured tag through the runner's own selection syntax
    Given the scenario "@ID-A-01" is staged with the tag "@quick"
    And the kind's smoke config is "{ tag: '@quick', every_file: true }"
    And the smoke list file is missing
    And the kind "scenario" runs a selection as "./record-run --tags={pattern}"
    When itos runs "tests smoke run scenario --workers=1"
    Then itos exits with code 0
    And "record-run" was given "--tags=@quick"
    And "record-run" was given "--workers=1"
    And "record-run" was not given "--tags=@ID-A-01"

  @ID-SMOKE-07 @slice-228
  Scenario: A tag smoke run returns the runner's failing exit status
    Given the scenario "@ID-A-01" is staged with the tag "@smoke"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    And "record-run" exits with code 7 after recording its arguments
    And the kind "scenario" runs a selection as "./record-run --tags={pattern}"
    When itos runs "tests smoke run scenario"
    Then itos exits with code 7
    And "record-run" was given "--tags=@smoke"

  @ID-SMOKE-08 @slice-228
  Scenario: Smoke ids lists only the live scenarios carrying the configured tag
    Given the scenario "@ID-A-01" is staged with the tag "@smoke"
    And a feature file "b.feature" with the live scenario "@ID-B-01"
    And a feature file "c.feature" with the wip scenario "@ID-C-01"
    And the kind's smoke config is "{ tag: '@smoke', every_file: false }"
    And the smoke list file is missing
    When itos runs "tests smoke ids scenario"
    Then itos exits with code 0
    And its output says "ID-A-01"
    And its output does not say "ID-B-01"
    And its output does not say "ID-C-01"

  # The working copy deliberately disagrees with the index. A check over
  # the working copy alone would accept 09 and reject 10 for the wrong tree.
  @ID-SMOKE-09 @slice-228
  Scenario: The hook refuses a staged live file without smoke even when the working copy has its tag
    Given the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    And the tag smoke config is committed without any feature files
    And a feature file "b.feature" with the live scenario "@ID-B-01"
    And the scenario "@ID-B-01" has the tag "@smoke" in the working tree only
    When the commit-msg hook checks the message "feat: add the scenario"
    Then itos exits with code 1
    And its output says "b.feature"
    And its output says "@smoke"

  @ID-SMOKE-10 @slice-228
  Scenario: The hook accepts staged smoke coverage even when the working copy loses its tag
    Given the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    And the tag smoke config is committed without any feature files
    And a feature file "b.feature" with the live scenario "@ID-B-01"
    And the scenario "@ID-B-01" is staged with the tag "@smoke"
    And the scenario "@ID-B-01" loses the tag "@smoke" in the working tree only
    When the commit-msg hook checks the message "feat: add the scenario"
    Then itos exits with code 0

  @ID-SMOKE-11 @slice-228
  Scenario: CI reads tag smoke membership from the requested committed tree
    Given the CI steps run the named tests of the kind "scenario"
    And the scenario "@ID-A-01" is staged with the tag "@smoke"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    And the commit "feat: choose the smoke scenario" on top of it
    And the scenario "@ID-A-01" loses the tag "@smoke" in the working tree only
    And the scenario "@ID-A-02" has the tag "@smoke" in the working tree only
    When itos plans CI over the commits after the first with data from HEAD
    Then itos exits with code 0
    And the planned scenario selection includes "ID-A-01"
    And the planned scenario selection does not include "ID-A-02"

  # Diff review of slice 228: the runner selects tags even on scenarios
  # without IDs. Completeness is about those scenarios, not the ID listing.
  @ID-SMOKE-13 @slice-228 @bug-167
  Scenario: A smoke-tagged WIP scenario without an ID is refused
    Given the feature file "a.feature" has an ID-less scenario tagged "@wip @smoke"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario"
    Then itos exits with code 1
    And its output says "a.feature"
    And its output says "@wip"
    And its output says "@smoke"

  @ID-SMOKE-14 @slice-228 @bug-167
  Scenario: A live scenario without an ID still needs smoke coverage
    Given the feature file "a.feature" has an ID-less scenario tagged ""
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario"
    Then itos exits with code 1
    And its output says "a.feature"
    And its output says "@smoke"

  @ID-SMOKE-15 @slice-228 @bug-167 @guard
  Scenario: A live smoke-tagged scenario without an ID covers its file but adds no ID
    Given the feature file "a.feature" has an ID-less scenario tagged "@smoke"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario --json"
    Then itos exits with code 0
    And the smoke check reports 0 IDs
    When itos runs "tests smoke ids scenario --json"
    Then itos exits with code 0
    And the smoke IDs are empty

  @ID-SMOKE-16 @slice-228 @bug-167
  Scenario: The tag smoke check counts IDs from the features override
    Given a smoke copy in "copy" with the tagged scenario "@ID-COPY-01"
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario --features copy --json"
    Then itos exits with code 0
    And the smoke check reports 1 IDs

  # The tag passed to the runner selects ID-less smoke scenarios too. CI
  # must not reduce that selection to the smoke IDs it can list.
  @ID-SMOKE-18 @slice-228 @bug-168 @wip
  Scenario: CI passes the smoke tag to the runner when the smoke scenarios have no IDs
    Given the CI steps run the named tests of the kind "scenario"
    And the feature file "a.feature" has an ID-less scenario tagged "@quick"
    And the kind's smoke config is "{ tag: '@quick', every_file: true }"
    And the smoke list file is missing
    And the kind "scenario" runs a selection as "./record-run --tags={pattern}"
    And the commit "test: select the smoke tag" naming the task "T-001" on top of it
    When itos runs CI over the commits after the first
    Then itos exits with code 0
    And "record-run" was given "--tags=@quick"

  @ID-SMOKE-17 @slice-228 @bug-167
  Scenario: The tag smoke check does not read malformed files outside the features override
    Given a smoke copy in "copy" with the tagged scenario "@ID-COPY-01"
    And the file "features/a.feature" contains malformed Gherkin
    And the kind's smoke config is "{ tag: '@smoke', every_file: true }"
    And the smoke list file is missing
    When itos runs "tests smoke check scenario --features copy --json"
    Then itos exits with code 0
    And the smoke check reports 1 IDs
