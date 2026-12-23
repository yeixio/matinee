---
title: People and accounts
description: Give everyone their own account, make admins, reset passwords, and change your own.
sidebar:
  order: 1
---

Everyone in your household can have their own account, with their own watch history, watch list, collections and theme. Admins add accounts under **Settings → People and profiles → People**.

![The People settings: two accounts and the admin, with the form to add another](../images/people.webp)

## Add someone

Type a username and a password (at least 8 characters), tick **Admin** if they should be able to change settings, and click **Add**. Give them the username and password; they can change the password themselves.

## Admins and everyone else

| | Admins | Everyone else |
| --- | --- | --- |
| Watch, keep a watch list, make their own collections | ✓ | ✓ |
| Ask for movies and shows (with [Radarr or Sonarr](/docs/server/radarr-and-sonarr/)) | ✓, added straight away | ✓, if the server allows it |
| Change settings, add libraries, manage people and profiles | ✓ | |
| Share collections with everyone | ✓ | |

## Manage accounts

Next to each person:

- **Make admin** or **Remove admin**.
- **Reset password** sets a new password and signs them out on every device.
- **Remove** deletes the account with its watch history, watch list and profiles. Their devices are signed out.

You can't remove yourself, and a server always keeps at least one admin.

## Change your own password

**Settings → You → Your account → Change password**. Changing it signs you out on your other devices.

![Your account: changing the password](../images/account.webp)

## People who don't want an account

On your home network, phones, TVs and browsers can [watch without signing in](/docs/server/home-network/#watching-without-signing-in), sharing one Home account. That's often enough for guests. For a family sharing one account, [profiles](/docs/household/profiles/) are lighter than separate accounts.

<!-- since: v0.1.10 -->
<!-- since: v0.2.18 -->
## Messages to everyone

To tell everyone about downtime or news, an admin writes a message under **Settings → People and profiles → Messages**. Choose **Who sees it** (everyone, the household or [friends](/docs/household/friends/)), an optional end time, and whether kids profiles see it too, then **Post message**. It shows as a banner at the top of Home, which each person can dismiss (once, for every device), and under the bell, so it reaches the apps' [notifications](/docs/apps/notifications/) too. **Take down** removes it early. Up to 20 messages can be up at once, of up to 500 characters each.

Turn on **Tell everyone during updates and restarts** for a message that goes up by itself while the server installs an update or restarts, and comes down after 15 minutes.
<!-- /since -->

## People outside your household

For friends and family who live elsewhere, send an [invite link](/docs/household/friends/) instead of making their account yourself. They pick their own username and password, and see only the libraries you share with them.
