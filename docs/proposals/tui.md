# Proposal: a terminal UI for power users

Status: accepted on 2026-12-28. The answers to all questions were the recommended ones (column a).

**Update, 2026-12-28: the picker is dropped.** `c8y util pick` will not be built. A pipeline such as `c8y users list | c8y util pick | c8y userreferences addUserToGroup --group operators` is too long to type to be quick. A key in the shell which opens a list for the current flag was suggested instead, and is not planned either. Step 1 of the plan is done. Steps 2 and 3 are dropped. The admin screen of step 4 was meant to follow the picker, so it needs a new decision before it starts. The text below is the proposal as it was accepted.

## Short answer

- **No full terminal UI (TUI).** A k9s for all of Cumulocity would mostly rebuild the web UI: dashboards, charts, maps and forms are better there.
- **Yes to one small command, `c8y util pick`.** It shows the piped objects as a list, the user marks some of them, and only these go to the next command. It helps with every bulk task, as it works with every command.
- **Then try one k9s-like screen for admin work, as an extension.** Users, groups and applications: mark rows, press a key. This is the part of k9s which fits here, and the documented web UI does not have it: it changes users one at a time.
- **A faster web UI is worth asking for too, but it is another project.** It would help more people, and it cannot be released from this repository. See option F.

The commands for the four common admin tasks exist already. What is slow is finding the right names and seeing the current state, not sending the change.

## What exists today

| Part | State in v3 |
|---|---|
| Session picker (`c8y sessions set`) | `promptui`: search, one choice |
| Confirmation, prompts, choice of a session mode | `survey` and `promptui`. A prompt reads the terminal, also when stdin is a pipe |
| Tab completion | users, groups, roles, devices, applications, tenants and more, from the tenant. One value at a time |
| Table views, `--progress`, `subscribe` commands | output only |
| `c8y applications open` | opens a page of the web UI for a device |
| Extensions with `pkg/extsdk` | get the session, its mode and `--dry`. A binary command can own the terminal |

- No library for full screens is in `go.mod`. `survey` has a multi-select, but it was [archived in April 2024](https://github.com/AlecAivazis/survey) and points to Bubble Tea. The [`promptui` README](https://github.com/manifoldco/promptui) shows no multi-select.
- `lipgloss` and `termenv`, which Bubble Tea also uses, are already in the build through `glamour`.

## Tasks

The first four are the common ones named by the maintainer. The commands were run against the fake server or with `--dry`, unless noted. The web UI steps are counted from the documentation, not from a tenant.

| | Task | Today with v3 | Web UI as documented | What a TUI adds |
|---|---|---|---|---|
| 1 | Create users quickly | `c8y util repeatcsv users.csv \| c8y users create --template input.value --sendPasswordResetEmail` | [6 steps per user](https://cumulocity.com/docs/standard-tenant/managing-users/) | Little. A form for one user, nothing for many |
| 2 | Assign users to groups | `c8y userreferences addUserToGroup --group operators --user adoe,bkim` | [3 steps per user](https://cumulocity.com/docs/standard-tenant/managing-permissions/), several groups at once | **Much**: see who is in which group, mark, assign |
| 3 | Subscribe, unsubscribe applications | `c8y tenants applications enable --tenant t100 --application myapp`, or `disable` | [2 actions per application](https://cumulocity.com/docs/enterprise-tenant/managing-tenants/), inside each tenant | **Much** for several tenants: see what each one has |
| 4 | Disable users | `c8y users update --id adoe,bkim --enabled=false` | [2 clicks per user](https://cumulocity.com/docs/standard-tenant/managing-users/) | **Some**: mark by sight, see the state |
| 4b | Disable device users | `c8y devices list --name "pump*" \| c8y devices user update --enabled=false` | [2 clicks per device user](https://cumulocity.com/docs/device-management-application/managing-device-data/) | Some, as 4 |
| 5 | Copy the groups of a user | `c8y users listUserMembership --id bkim \| c8y userreferences addUserToGroup --group -.id --user clee` | Copy is documented for inventory roles only | Little. Marking which groups to copy |
| 6 | Compare two users | `diff` of two `c8y users listUserMembership --id adoe --select name -o csv` | Open both users | Nothing |
| 7 | Triage alarms | `c8y alarms list --severity CRITICAL --status ACTIVE \| c8y alarms update --status ACKNOWLEDGED` | Not counted | Some: mark single alarms. All of a kind needs no TUI |
| 8 | Watch and retry operations | `c8y operations list --bulkOperationId 1 --status FAILED`, `c8y operations wait` | Not counted | Some: a live list. A retry command is missing, and is the better fix |
| 9 | Assign devices to a group | `c8y devices list --name "pump*" \| c8y devicegroups assignDevice --group 12345` | Not counted | Little with a good query, some without one |
| 10 | Roll out software | `c8y devices list --name "pump*" \| c8y software versions install --software ntp --version 1.0` (flags checked, not run) | [One device first, then "Schedule as bulk operation"](https://cumulocity.com/docs/device-management-application/managing-device-data/) | Nothing for the start, some to follow it |
| 11 | Look around in the inventory | `c8y devices list`, `c8y applications open --device 12345` | Its main strength | Nothing |
| 12 | Follow live measurements | `c8y measurements subscribe --device 12345 --duration 10m` | Charts | Nothing. A chart in a terminal is worse |

The documentation pages of 1 to 4 describe no selection of several users, tenants or applications. The UI may have more than its documentation says, which was not checked in a tenant.

So a TUI does not only recreate the web UI. It adds something where the user has to **see the objects, choose some of them by eye, and do the same thing to all**. It adds nothing where a query already describes them.

## What other tools show

| Tool | Why people use it | What it means here |
|---|---|---|
| [k9s](https://k9scli.io/) | Watches the cluster all the time. [Space marks rows](https://github.com/derailed/k9s/blob/master/internal/view/table.go) and a key acts on them. [`--readonly`](https://k9scli.io/topics/commands/) turns changes off | The fast part is "list, mark, key". Much of the rest is logs, restarts and live state, which users and groups do not have |
| [lazygit](https://github.com/jesseduffield/lazygit) | Makes steps easy which are hard on the command line, such as staging single lines | Our admin commands are not hard. The names are hard to remember |
| [gh-dash](https://github.com/dlvhdr/gh-dash) | Own lists of pull requests, own keys which run commands. It is an extension, not a part of `gh` | A model for the admin screen: separate, optional, and it runs the existing commands |
| [fzf](https://github.com/junegunn/fzf) | Reads a list, writes the chosen lines. `-m` marks several | The smallest tool which solves the problem, and it fits pipelines |

## Options

| | A: commands and docs | B: `c8y util pick` | C: screens in c8y | D: full TUI | E: admin screen as an extension | F: faster web UI |
|---|---|---|---|---|---|---|
| Benefit | fixes real gaps | every bulk task | tasks 2, 3, 4, 7, 8 | all, but mostly as the web UI | tasks 1 to 4 | tasks 1 to 4 for everyone, no terminal needed |
| Effort | small | small | medium | very large | medium | medium as a plugin, unknown in the product |
| Maintenance | none | one command | each screen follows the API | a second product | own releases, may lag behind | Web SDK updates, or the product team |
| Size of `c8y` | 0 | about +1.2 MB of 54 MB | about the same | more | 0, own binary | 0 |
| Startup | same | same | same | same | same | n/a |
| Without a terminal | same | an error, never waits | must be blocked | must be blocked | must be blocked | n/a |
| Accessibility | best | needs a plain mode | hard | hard | hard | browser support |

- **Size** was measured with a throwaway build which links Bubble Tea with its list and table: 53.8 MB became 55.0 MB, with 8 more modules. `c8y version` took 0.06 to 0.08 s in both. The trial used v1 of the library. Its module is now deprecated in favor of `charm.land/bubbletea/v2`, which was not measured.
- **Windows:** the current prompts already open `CON` when stdin is a pipe. The picker needs a real test in PowerShell and Windows Terminal, which was not done.
- **PowerShell:** the picker reads and writes lines, as all commands do.
- **Accessibility:** a screen which redraws itself is hard for a screen reader. [GitHub reworked the prompts and spinners of `gh`](https://github.blog/changelog/2025-05-01-improved-accessibility-features-in-github-cli) for this reason. The picker needs a mode with a numbered list and typed numbers.
- **Tests in CI:** the choice logic is tested without a terminal, and one test runs the pipeline in a pseudo-terminal. A small script did this for the trial below. Each full screen needs many more of these tests.

### Option F: a faster web UI instead?

It is the better answer for administrators who do not use a terminal, and it has single sign-on and permissions already.

- The table of the Web SDK [has selectable rows and bulk actions](https://resources.cumulocity.com/documentation/websdk/ngx-components/components/DataGridComponent.html). So marking several users looks possible without a new component.
- No keyboard shortcuts or command palette were found in the documentation. The closest was [Enter and Escape in dialogs](https://community.cumulocity.com/t/march-14-2024-consistent-support-of-enter-and-escape-keys/11833).
- It could be a request to the product team, or a plugin. How a plugin adds a page to the Administration application today was not confirmed.
- It does not help with pipelines, csv files, several sessions or `--dry`.

The two do not compete. The request to the product team can be written now, with tasks 2 to 4 as the examples. The picker does not have to wait for it.

## Recommendation

A, then B, then E as a trial which may be stopped. F as a request outside this repository. Not C, as the same screens can live in an extension without making `c8y` larger. Not D, as most of it would repeat the web UI.

### Users and groups in detail

The best command today, when the names are known:

```bash
c8y userreferences addUserToGroup --group operators --user adoe,bkim
```

New users from a file, straight into a group:

```bash
c8y util repeatcsv users.csv \
| c8y users create --template input.value --sendPasswordResetEmail \
| c8y userreferences addUserToGroup --group operators
```

Two problems turned up while trying this:

1. **`--group operators,readers` uses only the first group.** The exit code is 0 and there is no message. `deleteUserFromGroup` does the same. Whether v2.60.0 does it too was not checked.
2. **The confirmation does not say who or what.** It reads `Add user to group on host ... (tenant t1)`, without the user and the group.

### Mockup: the picker

```text
$ c8y users list --includeAll | c8y util pick | c8y userreferences addUserToGroup --group operators

Filter: do                                              2 marked, 3 of 148 shown
    USERNAME   NAME          EMAIL                 ENABLED
  [x] adoe     Alex Doe      adoe@example.com      true
> [x] bdorn    Bo Dorn       bdorn@example.com     true
  [ ] cdoyle   Casey Doyle   cdoyle@example.com    false
space mark   ctrl+a mark shown   enter continue   esc cancel

Confirm (job: 1)
Add user adoe to group operators on host example.cumulocity.com (tenant t1)
[y] Yes  [a] Yes to All  [n] No  [l] No to All
```

The same command for the other tasks:

```bash
c8y users list --includeAll | c8y util pick | c8y users update --enabled=false
c8y tenants list --includeAll | c8y util pick | c8y tenants applications enable --tenant -.id --application myapp
c8y alarms list --status ACTIVE | c8y util pick | c8y alarms update --status ACKNOWLEDGED
```

Rules:

- It writes the marked objects unchanged to stdout, and draws on the terminal. It never sends a request, so `--dry` and the session mode stay with the command which changes something.
- Enter without a mark is an error. It does not take the current row.
- After a cancel it writes nothing and exits with an error. The next command gets an empty pipe and sends nothing. Its exit code is 0, so a script sees the cancel only with `pipefail`.
- Without a terminal, in CI, or with prompts turned off it fails at once.
- `c8y mcp serve` refuses it by name. Checking for a terminal is not enough, as the server can be started from one.

This works today with other tools, e.g. `c8y users list --includeAll --select userName -o csv | gum filter --no-limit | c8y userreferences addUserToGroup --group operators`. The trial ran this with `gum` in a pseudo-terminal: the marked user was added, and Ctrl+C sent nothing. The built-in command adds the table, whole objects, the rules above, and no second install.

### Mockup: the admin screen (extension, trial)

```text
$ c8y admin

 t1  example.cumulocity.com          mode: dev         [1] Users  [2] Groups  [3] Applications
 Filter: @example.com                                                 2 marked, 3 of 148
     USERNAME   NAME          GROUPS                 ENABLED
 [x] adoe       Alex Doe      readers                true
>[x] bkim       Bo Kim                               true
 [ ] clee       Casey Lee     operators, readers     false

 n new user   g groups   e enable   d disable   / filter   o open in browser   ? help

 +- Groups for 2 users ---------------+
 | [x] operators   add to 2           |
 | [-] readers     1 of 2, unchanged  |
 | [ ] business                       |
 | enter: show the commands           |
 +------------------------------------+
```

- Every key ends in a list of `c8y` commands which is shown first and runs after a confirmation. The user learns the commands, and can copy them into a script.
- The changes run through c8y, so the session mode, `--dry` and the activity log apply. A session which only allows reading starts it read-only.
- It has these three lists and no others. Device users are a filter of the users list.
- Showing the groups of each user may need one request per user, so they are loaded for the visible rows only.

## Plan

1. Fix the two problems above, and add a docs page "Users and groups" with the commands of tasks 1 to 6.
2. `c8y util pick` with the rules above, a plain mode, tests, and a check on Windows.
3. Use it for one beta. Collect what is still slow.
4. The extension with the users list and keys `g`, `e` and `d` only. Then groups and applications.
5. Stop the extension if the picker turned out to be enough, or if nobody but its author uses it.

Nothing here changes an existing script, except the fix of `--group a,b` (Q2).

## Decisions

| | Question | a (chosen) | b |
|---|---|---|---|
| Q1 | How far do we go? | picker first, then the admin screen as a trial | only the picker, or the admin screen at once |
| Q2 | `--group operators,readers` | add the user to every given group | an error which says that one group is allowed |
| Q3 | Where does the picker live? | a command of its own, `c8y util pick`, for all pipelines | a flag such as `--pick` on some commands |
| Q4 | Where does the admin screen live? | an extension in its own repository | in `c8y` |
| Q5 | Which library? | Bubble Tea v2, also for the picker | the multi-select of the archived `survey`, no new module |
| Q6 | What can the first admin screen do? | users: groups, enable, disable. Then applications | all four tasks at once |
| Q7 | The faster web UI | a request to the product team with tasks 2 to 4 | a plugin of our own, or nothing |
