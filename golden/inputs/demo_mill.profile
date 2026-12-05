# Synthetic machine profile for the gclint demo. Not a real machine.
name = DEMO-MILL-3AX
units = mm            # mm or inch; envelope, safe_z, feeds are in these units
x_min = 0.0
x_max = 500.0
y_min = 0.0
y_max = 300.0
z_min = -150.0
z_max = 100.0         # above safe_z, so that rapids at the safe Z are inside the travel
safe_z = 5.0          # program coordinates (G54 assumed zero offset)
max_feed = 5000       # units per minute
min_spindle = 100
max_spindle = 12000   # rev/min
tools = 1-20
