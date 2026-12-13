# TUI Keybindings

## Shared Navigation

### CardList (used by: Timeline, Notifications, Repository, My Repository, List Posts, Memos, Inherited Memos, Personal Memos, Issues, Milestones, Sprints, Releases, Pull Requests)

| Key | Action |
|-----|--------|
| `j / down` | Move down |
| `k / up` | Move up |
| `g / home` | Jump to top |
| `G / end` | Jump to bottom |
| `ctrl+d / pgdown` | Half-page down |
| `ctrl+u / pgup` | Half-page up |
| `enter` | Open selected item or link |
| `;` | Next link |
| `,` | Previous link |
| `esc` | Unfocus link |

### SectionList (used by: Memo Detail, Issue Detail, Milestone Detail, Sprint Detail, Release Detail, SBOM, PR Detail)

| Key | Action |
|-----|--------|
| `j / down` | Move down |
| `k / up` | Move up |
| `g / home` | Jump to top |
| `G / end` | Jump to bottom |
| `ctrl+d / pgdown` | Half-page down |
| `ctrl+u / pgup` | Half-page up |
| `enter` | Activate selected item or link |
| `;` | Next link |
| `,` | Previous link |
| `esc` | Unfocus link, then clear the highlight |
| `/` | Start inline search |
| `n` | Next search match |
| `N` | Previous search match |
| `enter` | Leave the search input, in search |
| `esc` | Close search, in search |

### VersionPicker (used by: History, Memo History, Issue History, Milestone History, Sprint History, Release History, PR History)

| Key | Action |
|-----|--------|
| `j / down` | Move down |
| `k / up` | Move up |
| `g` | Jump to top |
| `G` | Jump to bottom |
| `home` | Jump to top |
| `end` | Jump to bottom |
| `ctrl+d / pgdown` | Half-page down |
| `ctrl+u / pgup` | Half-page up |
| `enter` | Open detail |
| `esc / b` | Back (or exit detail) |
| `left` | Previous version |
| `right` | Next version |

### Navigation Panel (after `tab`)

| Key | Action |
|-----|--------|
| `j / down` | Move down, from the last item back to the first |
| `k / up` | Move up, from the first item back to the last |
| `home` | Jump to Search |
| `end` | Jump to Error Log |
| `1-9` | Jump to the n-th section, on its first item |
| `enter` | Open the item under the cursor |
| `esc / tab` | Put the cursor back on the shown view and focus the content |

A move of the cursor shows the view of its item in the content panel, and the focus stays in the navigation panel.

---

## Global Keys

### Core Keys

| Key | Action | Scope |
|-----|--------|-------|
| `esc` | Go back | Everywhere except Timeline |
| `@` | Notifications | Everywhere except Notifications |
| `%` | Analytics | Everywhere except Analytics |
| `!` | Errors | Everywhere except Error Log |
| `f` | Fetch updates | Everywhere except Detail/Thread/History |
| `/` | Search | Everywhere except Search |
| `tab` | Toggle nav/content focus | Global |
| `q` | Quit | Global |
| `?` | Help | Global |

### Extension Keys (uppercase, shown in sidebar)

| Key | Extension | Target View | Status |
|-----|-----------|-------------|--------|
| `S` | Social | Timeline | Active |
| `P` | PM | Board | Active |
| `R` | Review | Pull Requests | Active |
| `V` | Release | Releases | Active |
| `M` | Memo | Memos | Active |
| `C` | CI/CD | Actions | Planned |
| `O` | Operations | Operations | Planned |
| `Y` | Security | Security | Planned |
| `|` | DM | Dm | Planned |
| `F` | Portfolio | Overview | Planned |

---

## Social Extension

### Timeline

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `m` | My repo |
| `n` | New post |
| `p` | Push |
| `l` | Lists |
| `r` | Refresh |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### Search

| Key | Action |
|-----|--------|
| `esc` | Exit input |
| `down` | To results |
| `up` | To input |
| `/` | Search |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Search Help

| Key | Action |
|-----|--------|
| `j` | Scroll down |
| `k` | Scroll up |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Notifications

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `m` | Read |
| `M` | Read all |
| `u` | Unread |
| `U` | Unread all |
| `r` | Refresh |
| `F` | Filter |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Post Detail

| Key | Action |
|-----|--------|
| `c` | Comment |
| `y` | Repost |
| `e` | Edit |
| `X` | Retract |
| `h` | History |
| `d` | Diff |
| `v` | Raw |
| `r` | Repository |
| `/` | Search |
| `n` | Next match |
| `N` | Prev match |
| `left` | Prev |
| `right` | Next |
| `j` | Scroll down |
| `k` | Scroll up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `home` | Top |
| `end` | Bottom |
| `p` | Push |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Thread

| Key | Action |
|-----|--------|
| `c` | Comment |
| `y` | Repost |
| `e` | Edit |
| `X` | Retract |
| `h` | History |
| `d` | Diff |
| `v` | Raw |
| `r` | Repository |
| `/` | Search |
| `n` | Next match |
| `N` | Prev match |
| `left` | Prev |
| `right` | Next |
| `j` | Scroll down |
| `k` | Scroll up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `home` | Top |
| `end` | Bottom |
| `p` | Push |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Repository

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `l` | Lists |
| `a` | Add to my lists |
| `b` | Branches |
| `t` | Tags |
| `c` | Code |
| `[/]` | Older/newer |
| `r` | Refresh |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### My Repository

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New post |
| `p` | Push |
| `l` | Lists |
| `b` | Branches |
| `w` | Changes |
| `t` | Tags |
| `c` | Code |
| `r` | Refresh |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### List Picker

| Key | Action |
|-----|--------|
| `n` | New list |
| `D` | Delete list |
| `m` | My repo |
| `j` | Down |
| `k` | Up |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### List Posts

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `r` | Repositories |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### List Repos

| Key | Action |
|-----|--------|
| `a` | Add repository |
| `x` | Remove repository |
| `j` | Down |
| `k` | Up |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Repository Lists

| Key | Action |
|-----|--------|
| `r` | Repositories |
| `j` | Down |
| `k` | Up |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Branches

| Key | Action |
|-----|--------|
| `enter` | Open |
| `c` | Code |
| `t` | Tags |
| `j` | Down |
| `k` | Up |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Code

| Key | Action |
|-----|--------|
| `enter` | Open |
| `backspace` | Parent |
| `j` | Down |
| `k` | Up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `g/G` | Top/bottom |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Tags

| Key | Action |
|-----|--------|
| `enter` | Open |
| `c` | Code |
| `j` | Down |
| `k` | Up |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Changes

| Key | Action |
|-----|--------|
| `j` | Next file |
| `k` | Prev file |
| `s` | Stage |
| `u` | Unstage |
| `S/U` | Stage/unstage all |
| `C` | Commit |
| `e/E` | Expand |
| `w` | Wrap |
| `v` | View mode |
| `[/]` | Prev/next hunk |
| `/` | Search |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Explore

| Key | Action |
|-----|--------|
| `enter` | Open |
| `r` | Related |
| `j` | Down |
| `k` | Up |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Post Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

---

## PM Extension

### Board

| Key | Action |
|-----|--------|
| `n` | New |
| `m` | Mine |
| `x` | Collapse col |
| `s` | Swimlanes |
| `K` | Forks |
| `r` | Refresh |
| `up` | Up |
| `down` | Down |
| `left` | Prev col |
| `right` | Next col |
| `</>` | Move |
| `home` | First |
| `end` | Last |
| `p` | Push |
| `!` | Errors |
| `I` | Import |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Issues

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `F` | Filter |
| `m` | Mine |
| `K` | Forks |
| `r` | Refresh |
| `p` | Push |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### Issue Detail

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `A` | Adopt |
| `c` | Comment |
| `n` | Sub-issue |
| `e` | Edit |
| `m` | Milestone |
| `s` | Sprint |
| `h` | History |
| `v` | Raw |
| `/` | Search |
| `C` | Close |
| `X` | Retract |
| `left` | Prev |
| `right` | Next |
| `p` | Push |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Issue History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `A` | Accept |
| `X` | Decline |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Issue Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Milestones

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `F` | Filter |
| `m` | Mine |
| `r` | Refresh |
| `p` | Push |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### Milestone Detail

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `c` | Comment |
| `e` | Edit |
| `h` | History |
| `v` | Raw |
| `/` | Search |
| `C` | Close |
| `X` | Retract |
| `left` | Prev |
| `right` | Next |
| `p` | Push |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Milestone History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `A` | Accept |
| `X` | Decline |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Milestone Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Sprints

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `F` | Filter |
| `m` | Mine |
| `r` | Refresh |
| `p` | Push |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### Sprint Detail

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `c` | Comment |
| `e` | Edit |
| `h` | History |
| `v` | Raw |
| `/` | Search |
| `D` | Complete |
| `X` | Retract |
| `left` | Prev |
| `right` | Next |
| `p` | Push |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Sprint History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `A` | Accept |
| `X` | Decline |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Sprint Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### PM Config

| Key | Action |
|-----|--------|
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

---

## Review Extension

### Pull Requests

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `F` | Filter |
| `m` | Mine |
| `K` | Forks |
| `r` | Refresh |
| `p` | Push |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### PR Detail

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `A` | Adopt |
| `d` | Diff |
| `r` | Review |
| `c` | Comment |
| `M` | Merge |
| `C` | Close |
| `e` | Edit |
| `a` | Actions |
| `h` | History |
| `v` | Raw |
| `s` | Apply suggestion |
| `/` | Search |
| `left` | Prev |
| `right` | Next |
| `[/]` | Prev/next stack |
| `p` | Push |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### PR History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `A` | Accept |
| `X` | Decline |
| `i` | Interdiff |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### PR Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Files Changed

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `w` | Wrap |
| `v` | View mode |
| `tab` | Next file |
| `shift+tab` | Prev file |
| `[/]` | Prev/next hunk |
| `/` | Search |
| `j` | Scroll down |
| `k` | Scroll up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `c` | Comment |
| `!` | Errors |

### Interdiff

| Key | Action |
|-----|--------|
| `[/]` | Prev/next version |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

---

## Release Extension

### Releases

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `r` | Refresh |
| `p` | Push |
| `L` | Push lfs |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### Release Detail

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `s` | Sbom |
| `e` | Edit |
| `c` | Comment |
| `h` | History |
| `v` | Raw |
| `/` | Search |
| `X` | Retract |
| `left` | Prev |
| `right` | Next |
| `p` | Push |
| `L` | Push lfs |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### SBOM

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `/` | Search |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Release History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `A` | Accept |
| `X` | Decline |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Release Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

---

## Memo Extension

### Memos

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `r` | Refresh |
| `!` | Errors |
| `I` | Import |
| `tab` | Focus |
| `shift+tab` | Focus |

### Inherited Memos

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `m` | Manage |
| `r` | Refresh |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Personal Memos

| Key | Action |
|-----|--------|
| CardList navigation | (see Shared Navigation) |
| `n` | New |
| `p` | Push |
| `r` | Refresh |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Sessions

| Key | Action |
|-----|--------|
| `enter` | Open |
| `n` | New |
| `p` | Push |
| `d` | Gc |
| `j` | Down |
| `k` | Up |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Inherited Sources

| Key | Action |
|-----|--------|
| `n` | Add |
| `d` | Remove |
| `j` | Down |
| `k` | Up |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Memo Detail

| Key | Action |
|-----|--------|
| SectionList navigation | (see Shared Navigation) |
| `c` | Comment |
| `e` | Edit |
| `>` | Promote |
| `X` | Retract |
| `h` | History |
| `v` | Raw |
| `/` | Search |
| `left` | Prev |
| `right` | Next |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Memo History

| Key | Action |
|-----|--------|
| VersionPicker navigation | (see Shared Navigation) |
| `d` | Version diff |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Memo Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `[/]` | Shift pair |
| `,/.` | From anchor |
| `</>` | To anchor |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

---

## Core Views

### Analytics

| Key | Action |
|-----|--------|
| `r` | Refresh |
| `j` | Scroll down |
| `k` | Scroll up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `home` | Top |
| `end` | Bottom |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Settings

| Key | Action |
|-----|--------|
| `e` | Edit |
| `j` | Down |
| `k` | Up |
| `home` | First |
| `end` | Last |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Config

| Key | Action |
|-----|--------|
| `e` | Edit |
| `a` | Add |
| `j` | Down |
| `k` | Up |
| `home` | First |
| `end` | Last |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Cache

| Key | Action |
|-----|--------|
| `x` | Delete selected |
| `C` | Clear all |
| `D` | Clear db |
| `X` | Clear repos |
| `F` | Clear forks |
| `r` | Refresh |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Help

| Key | Action |
|-----|--------|
| `j` | Scroll down |
| `k` | Scroll up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `home` | Top |
| `end` | Bottom |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Error Log

| Key | Action |
|-----|--------|
| `j` | Scroll down |
| `k` | Scroll up |
| `x` | Clear all |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Commit Diff

| Key | Action |
|-----|--------|
| `e/E` | Expand |
| `w` | Wrap |
| `v` | View mode |
| `tab` | Next file |
| `shift+tab` | Prev file |
| `[/]` | Prev/next hunk |
| `/` | Search |
| `j` | Scroll down |
| `k` | Scroll up |
| `ctrl+d` | Half-page down |
| `ctrl+u` | Half-page up |
| `!` | Errors |

### Forks

| Key | Action |
|-----|--------|
| `a` | Add fork |
| `x` | Remove fork |
| `v` | Sort |
| `/` | Search |
| `!` | Errors |
| `tab` | Focus |
| `shift+tab` | Focus |

### Identity

| Key | Action |
|-----|--------|
| `d` | Toggle DNS verification |
| `r` | Resolve email |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

### Site

| Key | Action |
|-----|--------|
| `e` | Edit |
| `j` | Down |
| `k` | Up |
| `home` | First |
| `end` | Last |
| `p` | Push |
| `!` | Errors |
| `/` | Search |
| `tab` | Focus |
| `shift+tab` | Focus |

---

## Mouse Support

All views support mouse wheel scrolling and click-to-select/activate. CardList and SectionList views provide full mouse support including link zone clicking via the AnchorCollector system. Simple list views (List Picker, List Repos, Repository Lists, PM Config, Settings, Config) support wheel scroll and click-to-select/activate via zone marking. Board view supports column header clicks and issue selection. Cache view is action-based with no cursor, so mouse is not applicable.

## Confirmation Dialogs

Retract, delete, merge, close, and remove actions show a `[y/n]` confirmation prompt:
- `y` / `Y` - Confirm action
- `n` / `N` / `esc` - Cancel

All confirmations use the shared `ConfirmDialog` component.

`p` reaches every default push remote. Its confirm leads with how the list was resolved and names each target; `a` on it re-targets to every configured remote and confirms again before pushing. A remote picker comes first only when several s3 remotes exist and none is configured.
