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

### Give user groups access to applications

A user group is called a global role in the web UI. The group keeps the applications which it has.

<CodeExample>

```bash
c8y usergroups applications assign --group "Global Manager" --application helloworld
c8y usergroups applications assign --group business,readers --application cockpit,devicemanagement
```

</CodeExample>

Give the group exactly these applications, and remove all others:

<CodeExample>

```bash
c8y usergroups applications set --group "Global Manager" --application helloworld,cockpit,devicemanagement
```

</CodeExample>

Give an application to all groups which match. Use `--includeAll`, as `--filter` only sees the groups which were read:

<CodeExample>

```bash
c8y usergroups list --includeAll --filter "name like ops-*" |
    c8y usergroups applications assign --application helloworld
```

</CodeExample>

List the applications of a group, and copy them to another group:

<CodeExample>

```bash
c8y usergroups applications list --group business
c8y usergroups applications list --group business |
    c8y usergroups applications assign --group readers --application -
```

</CodeExample>

Remove one application, or all of them:

<CodeExample>

```bash
c8y usergroups applications unassign --group readers --application cockpit
c8y usergroups applications unassign --group readers --application "*"
```

</CodeExample>

### Find the user groups which have an application

For example, before you delete the application. Users who have the application on their own are not shown.

<CodeExample>

```bash
c8y usergroups list --application helloworld --select id,name
```

</CodeExample>

Remove the application from all of these groups:

<CodeExample>

```bash
c8y usergroups list --application helloworld |
    c8y usergroups applications unassign --application helloworld
```

</CodeExample>

### Copy the groups of a user to another user

<CodeExample>

```bash
c8y users groups list --user jdoe --includeAll |
    c8y users groups assign --user bkim --group -
```

</CodeExample>

### Give inventory roles to users

An inventory role gives a user permissions for one device (`--device`) or device group (`--devicegroup`), and everything below it.

<CodeExample>

```bash
c8y inventoryroles list
c8y users inventoryroles assign --user jdoe,bkim --devicegroup "Building 1" --role "Reader,Operations: Restart Device"
```

</CodeExample>

- The roles are added. The user keeps the other roles for the device group.
- `--device` only finds the names of devices, and `--devicegroup` only the names of device groups. You can use both in one command.

Give a user a role for a list of devices:

<CodeExample>

```bash
c8y devices list --name "pump*" --includeAll |
    c8y users inventoryroles assign --user jdoe --role Reader --device -
```

</CodeExample>

List the inventory roles of a user, and copy them to another user:

<CodeExample>

```bash
c8y users inventoryroles list --user jdoe --select "managedObject,roles.*.name"
c8y users inventoryroles list --user jdoe |
    c8y users inventoryroles assign --user bkim --device - --role -
```

</CodeExample>

Remove one role, or all inventory roles of the user:

<CodeExample>

```bash
c8y users inventoryroles unassign --user bkim --devicegroup "Building 1" --role Reader
c8y users inventoryroles unassign --user bkim --device "*" --devicegroup "*" --role "*"
```

</CodeExample>

Each role is confirmed on its own, unless you use `--force`.

### Create an inventory role

<CodeExample>

```bash
c8y inventoryroles create --name "Restart devices" --template "{permissions: [{scope: 'OPERATION', type: 'c8y_Restart', permission: 'ADMIN'}]}"
```

</CodeExample>

A role which is assigned to a user cannot be deleted. Unassign it first.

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
