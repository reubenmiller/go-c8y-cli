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
    c8y userreferences addUserToGroup --group business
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
    c8y userreferences addUserToGroup --group business
```

</CodeExample>

Use `--dry` on `users create` to check the users before they are created.

### Add several users to several groups

Every user is added to every group. A user who is in the group already is not an error.

<CodeExample>

```bash
c8y userreferences addUserToGroup --group business,readers --user jdoe,bkim
```

</CodeExample>

- All groups are looked up first. If one of them does not exist, the user is not added to any group.
- Each membership is confirmed, and printed, on its own. A pipeline after the command gets the user once for each group.

Remove them again:

<CodeExample>

```bash
c8y userreferences deleteUserFromGroup --group business,readers --user jdoe,bkim
```

</CodeExample>

### Give roles to several groups or users

Every role is given to every group. Use `addRoleToUser --user` for users.

<CodeExample>

```bash
c8y userroles addRoleToGroup --group business,readers --role ROLE_ALARM_READ,ROLE_EVENT_READ
```

</CodeExample>

### Copy the groups of a user to another user

<CodeExample>

```bash
c8y users listUserMembership --id jdoe --includeAll |
    c8y userreferences addUserToGroup --group -.id --user bkim
```

</CodeExample>

### Compare the groups of two users

```bash
diff <(c8y users listUserMembership --id jdoe --select name -o csv) \
     <(c8y users listUserMembership --id bkim --select name -o csv)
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
