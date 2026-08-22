package queue

const (
	StatusIdle    = "IDLE"
	StatusQueued  = "QUEUED"
	StatusClaimed = "CLAIMED"
	StatusMatched = "MATCHED"
)

const claimsExpiringKey = "claims:expiring"

const (
	joinResultOK         = "OK"
	joinResultIdempotent = "IDEMPOTENT"
	joinResultConflict   = "CONFLICT"

	leaveResultOK       = "OK"
	leaveResultIdle     = "IDLE"
	leaveResultConflict = "CONFLICT"
)

const joinLua = `
local stateKey = KEYS[1]
local queueKey = KEYS[2]
local entryKey = KEYS[3]
local playerID = ARGV[1]
local mode = ARGV[2]
local region = ARGV[3]
local rating = ARGV[4]
local joinedAt = ARGV[5]
local ttl = tonumber(ARGV[6])
local partyID = ARGV[7] or ''
local latency = ARGV[8] or '0'

local status = redis.call('HGET', stateKey, 'status')
if status == 'QUEUED' then
  local existingMode = redis.call('HGET', stateKey, 'mode')
  local existingRegion = redis.call('HGET', stateKey, 'region')
  if existingMode == mode and existingRegion == region then
    return 'IDEMPOTENT'
  end
  return 'CONFLICT'
end
if status == 'MATCHED' or status == 'CLAIMED' then
  return 'CONFLICT'
end

redis.call('HSET', stateKey, 'status', 'QUEUED', 'mode', mode, 'region', region, 'match_id', '', 'party_id', partyID, 'claim_token', '', 'worker_id', '')
redis.call('EXPIRE', stateKey, ttl)
redis.call('ZADD', queueKey, joinedAt, playerID)
redis.call('HSET', entryKey, 'mode', mode, 'region', region, 'rating', rating, 'latency', latency, 'joined_at', joinedAt, 'party_id', partyID)
redis.call('EXPIRE', entryKey, ttl)
return 'OK'
`

const joinManyLua = `
local ttl = tonumber(ARGV[1])
local mode = ARGV[2]
local region = ARGV[3]
local joinedAt = ARGV[4]
local partyID = ARGV[5]
local n = tonumber(ARGV[6])
local queueKey = 'queue:' .. mode .. ':' .. region

for i = 0, n - 1 do
  local pid = ARGV[7 + i * 3]
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status == 'MATCHED' or status == 'CLAIMED' then
    return 'CONFLICT'
  end
  if status == 'QUEUED' then
    local em = redis.call('HGET', 'player_state:' .. pid, 'mode')
    local er = redis.call('HGET', 'player_state:' .. pid, 'region')
    if em ~= mode or er ~= region then
      return 'CONFLICT'
    end
  end
end

local anyNew = false
for i = 0, n - 1 do
  local pid = ARGV[7 + i * 3]
  local rating = ARGV[8 + i * 3]
  local latency = ARGV[9 + i * 3]
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status ~= 'QUEUED' then
    anyNew = true
    redis.call('HSET', 'player_state:' .. pid, 'status', 'QUEUED', 'mode', mode, 'region', region, 'match_id', '', 'party_id', partyID, 'claim_token', '', 'worker_id', '')
    redis.call('EXPIRE', 'player_state:' .. pid, ttl)
    redis.call('ZADD', queueKey, joinedAt, pid)
    redis.call('HSET', 'queue_entry:' .. pid, 'mode', mode, 'region', region, 'rating', rating, 'latency', latency, 'joined_at', joinedAt, 'party_id', partyID)
    redis.call('EXPIRE', 'queue_entry:' .. pid, ttl)
  end
end
if anyNew then
  return 'OK'
end
return 'IDEMPOTENT'
`

const leaveLua = `
local stateKey = KEYS[1]
local entryKey = KEYS[2]
local playerID = ARGV[1]

local status = redis.call('HGET', stateKey, 'status')
if not status then
  return 'IDLE'
end
if status == 'MATCHED' or status == 'CLAIMED' then
  return 'CONFLICT'
end
if status ~= 'QUEUED' then
  redis.call('DEL', stateKey)
  redis.call('DEL', entryKey)
  return 'IDLE'
end

local mode = redis.call('HGET', stateKey, 'mode')
local region = redis.call('HGET', stateKey, 'region')
if mode and region then
  redis.call('ZREM', 'queue:' .. mode .. ':' .. region, playerID)
end
redis.call('DEL', stateKey)
redis.call('DEL', entryKey)
return 'OK'
`

const leaveManyLua = `
for i = 1, #ARGV do
  local status = redis.call('HGET', 'player_state:' .. ARGV[i], 'status')
  if status == 'MATCHED' or status == 'CLAIMED' then
    return 'CONFLICT'
  end
end

local anyQueued = false
for i = 1, #ARGV do
  local pid = ARGV[i]
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status == 'QUEUED' then
    anyQueued = true
    local mode = redis.call('HGET', 'player_state:' .. pid, 'mode')
    local region = redis.call('HGET', 'player_state:' .. pid, 'region')
    if mode and region then
      redis.call('ZREM', 'queue:' .. mode .. ':' .. region, pid)
    end
  end
  redis.call('DEL', 'player_state:' .. pid)
  redis.call('DEL', 'queue_entry:' .. pid)
end
if anyQueued then
  return 'OK'
end
return 'IDLE'
`

const claimLua = `
local queueKey = KEYS[1]
local matchID = ARGV[1]
local token = ARGV[2]
local workerID = ARGV[3]
local expireAt = ARGV[4]
local ttl = tonumber(ARGV[5])

for i = 6, #ARGV do
  local pid = ARGV[i]
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status ~= 'QUEUED' then
    return 0
  end
  local mode = redis.call('HGET', 'player_state:' .. pid, 'mode')
  local region = redis.call('HGET', 'player_state:' .. pid, 'region')
  if queueKey ~= ('queue:' .. mode .. ':' .. region) then
    return 0
  end
  if not redis.call('ZSCORE', queueKey, pid) then
    return 0
  end
end

local players = ''
for i = 6, #ARGV do
  local pid = ARGV[i]
  if i > 6 then
    players = players .. ' '
  end
  players = players .. pid
  redis.call('ZREM', queueKey, pid)
  redis.call('HSET', 'player_state:' .. pid, 'status', 'CLAIMED', 'match_id', matchID, 'claim_token', token, 'worker_id', workerID)
  redis.call('PERSIST', 'player_state:' .. pid)
  if ttl and ttl > 0 then
    redis.call('EXPIRE', 'queue_entry:' .. pid, ttl)
  end
end

local claimKey = 'claim:' .. matchID
redis.call('HSET', claimKey, 'token', token, 'worker_id', workerID, 'match_id', matchID, 'queue', queueKey, 'players', players)
redis.call('PEXPIREAT', claimKey, tonumber(expireAt) + 60000)
redis.call('ZADD', 'claims:expiring', expireAt, matchID)
return 1
`

const commitLua = `
local matchID = ARGV[1]
local token = ARGV[2]
local claimKey = 'claim:' .. matchID
local stored = redis.call('HGET', claimKey, 'token')
if not stored or stored ~= token then
  return 0
end
local players = redis.call('HGET', claimKey, 'players')
if not players or players == '' then
  return 0
end
for pid in string.gmatch(players, '%S+') do
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status ~= 'CLAIMED' then
    return 0
  end
  local existing = redis.call('HGET', 'player_state:' .. pid, 'claim_token')
  if existing ~= token then
    return 0
  end
end
for pid in string.gmatch(players, '%S+') do
  redis.call('DEL', 'queue_entry:' .. pid)
  redis.call('HSET', 'player_state:' .. pid, 'status', 'MATCHED', 'match_id', matchID, 'claim_token', '', 'worker_id', '')
  redis.call('PERSIST', 'player_state:' .. pid)
end
redis.call('DEL', claimKey)
redis.call('ZREM', 'claims:expiring', matchID)
return 1
`

const releaseLua = `
local matchID = ARGV[1]
local token = ARGV[2]
local ttl = tonumber(ARGV[3])
local claimKey = 'claim:' .. matchID
local stored = redis.call('HGET', claimKey, 'token')
if not stored or stored ~= token then
  return 0
end
local players = redis.call('HGET', claimKey, 'players') or ''
for pid in string.gmatch(players, '%S+') do
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status == 'CLAIMED' then
    local entry = redis.call('HGETALL', 'queue_entry:' .. pid)
    local mode = ''
    local region = ''
    local joinedAt = '0'
    for j = 1, #entry, 2 do
      if entry[j] == 'mode' then mode = entry[j + 1] end
      if entry[j] == 'region' then region = entry[j + 1] end
      if entry[j] == 'joined_at' then joinedAt = entry[j + 1] end
    end
    if mode ~= '' and region ~= '' then
      redis.call('ZADD', 'queue:' .. mode .. ':' .. region, joinedAt, pid)
    end
    redis.call('HSET', 'player_state:' .. pid, 'status', 'QUEUED', 'match_id', '', 'claim_token', '', 'worker_id', '')
    if ttl and ttl > 0 then
      redis.call('EXPIRE', 'player_state:' .. pid, ttl)
      redis.call('EXPIRE', 'queue_entry:' .. pid, ttl)
    end
  end
end
redis.call('DEL', claimKey)
redis.call('ZREM', 'claims:expiring', matchID)
return 1
`

const expireLua = `
local matchID = ARGV[1]
local nowMs = tonumber(ARGV[2])
local ttl = tonumber(ARGV[3])
local score = redis.call('ZSCORE', 'claims:expiring', matchID)
if not score then
  return 0
end
if tonumber(score) > nowMs then
  return 0
end
local claimKey = 'claim:' .. matchID
local players = redis.call('HGET', claimKey, 'players') or ''
for pid in string.gmatch(players, '%S+') do
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status == 'CLAIMED' then
    local entry = redis.call('HGETALL', 'queue_entry:' .. pid)
    local mode = ''
    local region = ''
    local joinedAt = '0'
    for j = 1, #entry, 2 do
      if entry[j] == 'mode' then mode = entry[j + 1] end
      if entry[j] == 'region' then region = entry[j + 1] end
      if entry[j] == 'joined_at' then joinedAt = entry[j + 1] end
    end
    if mode ~= '' and region ~= '' then
      redis.call('ZADD', 'queue:' .. mode .. ':' .. region, joinedAt, pid)
    end
    redis.call('HSET', 'player_state:' .. pid, 'status', 'QUEUED', 'match_id', '', 'claim_token', '', 'worker_id', '')
    if ttl and ttl > 0 then
      redis.call('EXPIRE', 'player_state:' .. pid, ttl)
      redis.call('EXPIRE', 'queue_entry:' .. pid, ttl)
    end
  end
end
redis.call('DEL', claimKey)
redis.call('ZREM', 'claims:expiring', matchID)
return 1
`

const renewLua = `
local matchID = ARGV[1]
local token = ARGV[2]
local expireAt = ARGV[3]
local claimKey = 'claim:' .. matchID
local stored = redis.call('HGET', claimKey, 'token')
if not stored or stored ~= token then
  return 0
end
redis.call('ZADD', 'claims:expiring', expireAt, matchID)
redis.call('PEXPIREAT', claimKey, tonumber(expireAt) + 60000)
return 1
`

const returnLua = `
local stateKey = KEYS[1]
local entryKey = KEYS[2]

local status = redis.call('HGET', stateKey, 'status')
if not status then
  return 'IDLE'
end
if status == 'QUEUED' or status == 'CLAIMED' then
  return 'CONFLICT'
end
if status == 'MATCHED' then
  redis.call('DEL', stateKey)
  redis.call('DEL', entryKey)
  return 'OK'
end
redis.call('DEL', stateKey)
redis.call('DEL', entryKey)
return 'IDLE'
`

const requeueLua = `
local ttl = tonumber(ARGV[1])
local i = 2
while i <= #ARGV do
  local pid = ARGV[i]
  local mode = ARGV[i + 1]
  local region = ARGV[i + 2]
  local rating = ARGV[i + 3]
  local joinedAt = ARGV[i + 4]
  local partyID = ARGV[i + 5]
  local latency = ARGV[i + 6]
  local status = redis.call('HGET', 'player_state:' .. pid, 'status')
  if status == 'MATCHED' or status == 'CLAIMED' then
    local queueKey = 'queue:' .. mode .. ':' .. region
    redis.call('ZADD', queueKey, joinedAt, pid)
    redis.call('HSET', 'player_state:' .. pid, 'status', 'QUEUED', 'mode', mode, 'region', region, 'match_id', '', 'party_id', partyID, 'claim_token', '', 'worker_id', '')
    redis.call('EXPIRE', 'player_state:' .. pid, ttl)
    redis.call('HSET', 'queue_entry:' .. pid, 'mode', mode, 'region', region, 'rating', rating, 'latency', latency, 'joined_at', joinedAt, 'party_id', partyID)
    redis.call('EXPIRE', 'queue_entry:' .. pid, ttl)
  end
  i = i + 7
end
return 1
`
