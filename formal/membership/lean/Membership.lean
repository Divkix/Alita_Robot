/-
  Join and leave classification of a ChatMemberUpdated:
  `chat_status.IsMember` and `chat_status.ExtractJoinLeftStatusChange`
  (alita/utils/chat_status/chat_status.go).

  A member is in the chat when their status is creator, administrator or
  member, or when it is restricted with `is_member` set. Telegram keeps a
  restricted user restricted after they leave, with `is_member` false. A
  captcha hold is such a restriction, so a held member who leaves arrives as
  restricted → restricted.

  `classifyOld` is the classifier before the fix: it returned (false, false)
  whenever the status did not change, so it dropped that leave and the
  matching rejoin. `classify` is the fixed one. The theorems show that the
  fix adds exactly those restricted → restricted transitions and changes
  nothing else.
-/

inductive Status where
  | creator | administrator | member | restricted | left | kicked
deriving DecidableEq, Repr

structure Member where
  status : Status
  isMember : Bool
deriving DecidableEq, Repr

/-- `chat_status.IsMember`. -/
def isMember (m : Member) : Bool :=
  match m.status with
  | .creator | .administrator | .member => true
  | .restricted => m.isMember
  | .left | .kicked => false

/-- `(wasMember, isMember)` before the fix. -/
def classifyOld (old new : Member) : Bool × Bool :=
  if old.status = new.status then (false, false) else (isMember old, isMember new)

/-- `(wasMember, isMember)` after the fix. -/
def classify (old new : Member) : Bool × Bool := (isMember old, isMember new)

/-- The handler filters in alita/modules/greetings.go. -/
def isJoin (c : Bool × Bool) : Bool := !c.1 && c.2
def isLeave (c : Bool × Bool) : Bool := c.1 && !c.2

/-- A join is exactly a non-member becoming a member. -/
theorem join_iff (o n : Member) :
    isJoin (classify o n) = true ↔ isMember o = false ∧ isMember n = true := by
  cases h1 : isMember o <;> cases h2 : isMember n <;> simp [isJoin, classify, h1, h2]

/-- A leave is exactly a member becoming a non-member. -/
theorem leave_iff (o n : Member) :
    isLeave (classify o n) = true ↔ isMember o = true ∧ isMember n = false := by
  cases h1 : isMember o <;> cases h2 : isMember n <;> simp [isLeave, classify, h1, h2]

/-- Never both: one update is a join, a leave, or neither. -/
theorem not_join_and_leave (o n : Member) :
    ¬ (isJoin (classify o n) = true ∧ isLeave (classify o n) = true) := by
  cases h1 : isMember o <;> cases h2 : isMember n <;> simp [isJoin, isLeave, classify, h1, h2]

/-- When the status changes, the fix answers as before. -/
theorem fix_agrees_on_status_change (o n : Member) (h : o.status ≠ n.status) :
    classifyOld o n = classify o n := by
  simp [classifyOld, classify, h]

/-- With an unchanged status, the fix reports a join or leave only for a
    restricted member whose `is_member` flipped. -/
theorem same_status_join_or_leave (o n : Member) (h : o.status = n.status)
    (hc : isJoin (classify o n) = true ∨ isLeave (classify o n) = true) :
    o.status = .restricted ∧ o.isMember ≠ n.isMember := by
  obtain ⟨os, om⟩ := o
  obtain ⟨ns, nm⟩ := n
  simp only at h
  subst h
  cases os <;> cases om <;> cases nm <;>
    simp_all [isJoin, isLeave, classify, isMember]

/-- The old classifier drops a held member's leave; the fixed one sees it. -/
theorem held_leave :
    isLeave (classifyOld ⟨.restricted, true⟩ ⟨.restricted, false⟩) = false ∧
    isLeave (classify ⟨.restricted, true⟩ ⟨.restricted, false⟩) = true := by
  decide

/-- The same for their rejoin, which Telegram reports with the restriction kept. -/
theorem held_rejoin :
    isJoin (classifyOld ⟨.restricted, false⟩ ⟨.restricted, true⟩) = false ∧
    isJoin (classify ⟨.restricted, false⟩ ⟨.restricted, true⟩) = true := by
  decide

/-- A restriction change while in the chat is neither a join nor a leave. -/
theorem restriction_change_is_no_event :
    classify ⟨.restricted, true⟩ ⟨.restricted, true⟩ = (true, true) ∧
    classify ⟨.member, false⟩ ⟨.restricted, true⟩ = (true, true) := by
  decide

#guard isLeave (classify ⟨.member, false⟩ ⟨.left, false⟩)
#guard isLeave (classify ⟨.restricted, true⟩ ⟨.kicked, false⟩)
#guard isJoin (classify ⟨.left, false⟩ ⟨.member, false⟩)
#guard !isJoin (classify ⟨.kicked, false⟩ ⟨.left, false⟩)
#guard !isLeave (classify ⟨.kicked, false⟩ ⟨.left, false⟩)
