# Cafe Contigo

## Abstract

This will be a web app that will be used the next time I host a cafe at home. 
The idea is to make people sign into it and complete challenges to get currency which they can then use to buy a drink from the barista. 
The system as a whole will also support the barista in drink queues.

Cafe contigo application will be a web based application that will provide a set of services:

1. "sign in" where you sign into the app to have an identifiable name
2. Challenges that you can complete
3. Currency that will be provided upon completion of challenges
4. Ordering menu and system to order drinks
5. Drink queue system for the barista
6. Live metrics

## High level design

There will be two client side portals. One for admin and session control. The other for user log in and engagement with the session. 

Both client will go to a backend which will have a persistence layer of Postgres.

### User client

This client will begin with a session log in page which will be accessible via QR code.
This will allow someone to log into a session with a unique name.
Upon logging in, the user will be prompted with their dashboard which will show the amount of curreny they have.
The footer bar will also have a section for challenges, a button for a menu and a section for metrics of that session.
User will be able to complete challenges to earn currency, then spend that currency on items in the menu.
The menu will be a full service food/beverage ordering POS.
The metrics will be for fun and will show leaderboard for top earners, biggest drinkers, most complicated drink order, most on time, least on time and potentially other metrics.
The vibe of the metrics is goofy funny.
This client will be browser based, not app based.

#### Challenges

As stated above, the challenges will be the way users will earn currency.
The goal of these challenges is to:
1. Spread out the barista load
2. Require people to interact with others they may not know as well.
3. Provide a sense of direction during the event.
4. Who doesn't love a soft competition?
A basic implementation of challenges will be a list of pre-created challenges associated with a session.
A user can open a challenge to see the details.
MVP will be no validation or integration between users for social challenges.
Expanded feature could allow two users to input each other's user id's in a field when completing challenges to track duo's and require an input for completing a challenge.

#### Menu

As stated above, a session will be pre populated with menu items.
These menu items will be viewable in a list following most recent UX for mobile based ordering.
The user client will be responsible for providing ordering items, customizable options per item, and the order processing.
The only check will be that there is enough currency at the moment of ordering. 

#### Metrics

There will be a visualization for the session metrics. See Session Metrics section below


#### Things to think about

Since this is browser based and not app based, there will be difficulties with users closing the app and reopening.
We will need to figure out how to make sure users can continue their session or log back into their session if they or their phone unloads the web app.

### Admin client

The admin client will be the other side of the UI.
This client will be responsible for session lifecycle (creation, start, stop, delete) and session management (menu, users, drink queue).
Pre session, the admin client will be mostly for management of a session and setting up the menu items, the challenges, the expected users (extended feature).
During the session, the admin UI will be mostly used to manage the drink order queueing system and admin tools.
Post session, the admin UI will be used to see metrics.

#### Sessions

A session is a high level concept that encompasses all other concepts.
The admin UI is where you can create sessions.
A session will have Challenges, Menu, Metrics, Users, Drinks Queue.
The admin UI is the single pane of glass for all sessions.
There will not be a user for the admin UI, so sessions will not be per user.
Unless I decide to do that, but it seems pointless tbh.

#### Drinks queue

As part of a session, there will be a drinks queue.
The drinks queue will accept user orders and display them for the barista.
The barista can manage the lifecycle of the drinks through the queue.

#### Menu

A menu will be associated with a session.
You can create a menu item pre session.
You can change the state of a menu item at any time (Available/Unavailable)

#### Session Metrics

Metrics will be to track fun stuff.
Current ideas:
1. Earliest user
2. Latest user
3. Richest user
4. Poorest user
5. Most complicated drink and user
6. Most challenges completed user
7. Most social user (most distinct challenge pairs) (extended feature)
8. Drinks made 
9. Grams of coffee grinded
9. Cat photos taken
10. Most caffeinated (most drinks sorted by least time since since first drink)

#### Admin tools

1. Admin add or subtract currency from user
2. Admin start session
3. Admin end session
4. Admin edit menu item


## Additional ideas that may not happen

**Menu items have photos** which would be a cool visualization.

**Users have photos** which could be used in metrics.

**Upload photo** as part of challenge.
Take picture with Tigo/Smudge challenges?
We could farm cat photos.

**Order work request tracking** so users can see how many drinks are ahead of them.
If this is implemented it would be useful to add a tracker in the user client so users can easily keep track of the progress of their order.

**Dynamic earning** based on who you complete challenges with.
We would need to populate a graph of all social connections.
Completing a challenge with someone further steps away grants you more currency than someone closer to you on the familiarity graph.

**Integration with partiful?**
This is self explanatory.
If there is an integration point with Partiful, then we can utilize this the partiful event as the session and pre populate user lists and utilize that to populate familiarity graph.

## Deeper design

Below is API design for certain concepts

#### Definitions

| Concept | Defintion |
| --- | --- |
| Session | The over arching concept that contains all users, metrics, menu, challenges. |
| User | A person who is attending and signed up into the session |
| Menu | List of orderable items during that session |
| Challenge | A task that belongs to a session that a user can complete to gain currency. |
| Currency | Fake money. Users start with 0. They can complete challenges to gain currency. Currency can be used to purchase menu items. |
| Metrics | Live session metrics for user entertainment. |
| Drinks queue | Queue that recieves menu orders. Used by barista to manage load. |
| 

### Session

#### CreateSession

**Create** a new session: POST

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |
| Name | Required | string | The name of the session |
| Description | Optional | string | Optional description of the session |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |
| SessionId | int | The id of the session |
| Name | string | The name of the session |
| State | string | The state of the session (ACTIVE, RUNNING, DEPRECATED)

---

#### GetSession

**Read** a new session: GET

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### UpdateSession

**Updated** a new session: PUT

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### DeleteSession

**DELETE** a new session: DELETE

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

### Menu

#### CreateMenuItem

**Create** a new menu item: POST

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### GetMenuItem

**Read** a menu item: GET

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### UpdateMenuItem

**Update** a menu item: PUT

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### DeleteMenuItem

**Delete** a menu item: DELETE

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

### User

#### CreateNewUser

**Create** a new user: POST

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### GetUser

**Read** a  user: GET

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### AdminUpdateUser

**Update** an existing user: PUT

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---

#### AdminDeleteUser

**Delete** an existing user: DELETE

**Request**

| Field | Required/Optional | Type | Description |
| --- | --- | --- | --- |

**Response**

| Field | Type | Description | 
| ---  | --- | --- |

---