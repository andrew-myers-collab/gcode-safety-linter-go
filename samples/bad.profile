# Synthetic bad profile for the gclint tests. It must give GC100 and exit 2.
name = DEMO-BAD-PROFILE
units = mm
x_min = 600.0         # x_min >= x_max: GC100
x_max = 500.0
y_min = 0.0
y_max = 300.0
z_min = -150.0
z_max = 100.0
safe_z = 5.0
max_feed = 5000
min_spindle = 100
max_spindle = 12000
spindle_max = 9000    # unknown key: GC100
tools = 1-20
