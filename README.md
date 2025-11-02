# platai

uv run uvicorn main:app --reload

Description of app:
The app neeeds functions for generating a recipe, posting what ingredients the user has, posting preferences, different preference profiles that are active (for example everyday cooking, weekend preferences or dinner party with vegetarians)

Endpoint Requirements:

Users
POST /users → create user
GET /users/{user_id} → fetch user

Pantry
PUT /users/{user_id}/pantry → replace pantry in bulk
POST /users/{user_id}/pantry → add one item
GET /users/{user_id}/pantry → list items
DELETE /users/{user_id}/pantry/{item_id} → remove item

Profiles (preferences)
POST /users/{user_id}/profiles → create (everyday/weekend/dinner party etc.)
GET /users/{user_id}/profiles → list
PATCH /users/{user_id}/profiles/{profile_id} → update
POST /users/{user_id}/profiles/{profile_id}/activate → set active
GET /users/{user_id}/profiles/active → get active profile

Recipe generation
POST /recipes/generate → returns a generated recipe that respects pantry + preferences



Technologies:
The backend API should be written in golang or python. 
The backend API should use postgres as a database to store persistent data.


Infrastructure:
PostgreSQL
Frontend CDN
API gateway
Backend container

Tests:

1. Add a user called alex
curl -sX POST http://localhost:8000/users \
  -H 'Content-Type: application/json' \
  -d '{"email":"alex@example.com","display_name":"Alex"}'

2. Add to pantry for user with id 1
curl -sX PUT http://localhost:8000/users/1/pantry \
  -H 'Content-Type: application/json' \
  -d '[
    {"name":"tomato","quantity":3,"unit":"pcs","tags":["produce","fresh"]},
    {"name":"pasta","quantity":250,"unit":"g","tags":["dry"]},
    {"name":"basil","quantity":10,"unit":"leaves","tags":["fresh"]}
  ]'

3. Create a profile for a Vegetarian dinner party
curl -sX POST http://localhost:8000/users/1/profiles \
  -H 'Content-Type: application/json' \
  -d '{
    "name":"Dinner party (vegetarian)",
    "kind":"dinner_party",
    "diet":"vegetarian",
    "allergies":[],
    "dislikes":["olives"],
    "cuisines":["italian"],
    "max_time_minutes":40,
    "difficulty":"easy",
    "max_ingredients":12
  }'

4. Generate a recipe
curl -sX POST http://localhost:8000/recipes/generate \
  -H 'Content-Type: application/json' \
  -d '{
    "user_id": 1,
    "servings": 4,
    "must_use": ["tomato"],
    "avoid": ["chili"]
  }'

