---
title: Users and groups
---

import CodeExample from '@site/src/components/CodeExample';

A user group is called a global role in the Cumulocity UI.

### Create a user

The user gets an email to set the password. The new user can be piped to the next command, for example to add it to a group.

<CodeExample>

```bash
c8y users create --userName "jdoe" --email "jdoe@example.com" --firstName "Jane" --lastName "Doe" --sendPasswordResetEmail |
    c8y users groups assign --group business
```

</CodeExample>

### Create users from a file

```text title="file: users.csv"
userName,email,firstName,lastName
jdoe,jdoe@example.com,Jane,Doe
bkim,bkim@example.com,Bo,Kim
```

<CodeExample>

```bash
c8y util repeatcsv users.csv |
    c8y users create --template "input.value" --sendPasswordResetEmail |
    c8y users groups assign --group business
```

</CodeExample>

Use `--dry` on `users create` to check the users before they are created.

### Add several users to several groups

Every user is added to every group. A user who is in the group already is not an error.

<CodeExample>

```bash
c8y users groups assign --group business,readers --user jdoe,bkim
```

</CodeExample>

- All groups are looked up first. If one of them does not exist, the user is not added to any group.
- Each membership is confirmed, and printed, on its own. A pipeline after the command gets the user once for each group.

Remove them again:

<CodeExample>

```bash
c8y users groups unassign --group business,readers --user jdoe,bkim
```

</CodeExample>

With `--group "*"`, a user is removed from all of its groups. A name such as `--group "dev-*"` is every group of the user which matches.

### Give roles to several groups or users

Every role is given to every group. Use `c8y users roles assign --user` for users.

<CodeExample>

```bash
c8y usergroups roles assign --group business,readers --role ROLE_ALARM_READ,ROLE_EVENT_READ
```

</CodeExample>

List them, and copy them to another group:

<CodeExample>

```bash
c8y usergroups roles list --group business
c8y usergroups roles list --group business --includeAll |
    c8y usergroups roles assign --group readers --role -
```

</CodeExample>

Remove the roles which match a pattern, or all of them:

<CodeExample>

```bash
c8y usergroups roles unassign --group readers --role "ROLE_ALARM_*"
c8y usergroups roles unassign --group readers --role "*"
```

</CodeExample>

Each role is confirmed on its own, unless you use `--force`. Write the quotes, so that your shell does not replace the `*`.

### Copy the groups of a user to another user

<CodeExample>

```bash
c8y users groups list --user jdoe --includeAll |
    c8y users groups assign --user bkim --group -
```

</CodeExample>

### Compare the groups of two users

```bash
diff <(c8y users groups list --user jdoe --select name -o csv) \
     <(c8y users groups list --user bkim --select name -o csv)
```

### Disable users

<CodeExample>

```bash
c8y users update --id jdoe,bkim --enabled=false
```

</CodeExample>

Disable the users of devices:

<CodeExample>

```bash
c8y devices list --name "pump*" --includeAll |
    c8y devices user update --enabled=false
```

</CodeExample>
