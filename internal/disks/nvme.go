package disks

import "encoding/binary"

// parseHealth reads the SMART / Health Information page from the NVMe specification.
func parseHealth(page []byte, disk *Health) {
	if len(page) < 192 {
		return
	}
	whole := func(value int) *int { return &value }
	long := func(at int) *int64 { // the counters have 128 bits, but the upper half is never needed
		value := int64(binary.LittleEndian.Uint64(page[at:]) & (1<<63 - 1))
		return &value
	}
	terabytes := func(at int) *float64 {
		value := float64(binary.LittleEndian.Uint64(page[at:])) * 512_000 / 1e12
		return &value
	}
	disk.Critical = page[0] & 0x1f
	if kelvin := int(binary.LittleEndian.Uint16(page[1:])); kelvin > 200 && kelvin < 450 {
		disk.Temperature = whole(kelvin - 273)
	}
	disk.Spare, disk.SpareLeast, disk.Wear = whole(int(page[3])), whole(int(page[4])), whole(int(page[5]))
	disk.Read, disk.Written = terabytes(32), terabytes(48)
	disk.Hours, disk.Unsafe, disk.Errors = long(128), long(144), long(160)
}

// parseSmart reads the table of ATA attributes. It takes only those that mean the same for all manufacturers.
func parseSmart(values, limits []byte, disk *Health) {
	const first, size, count = 2, 12, 30
	if len(values) < first+size*count {
		return
	}
	limit := map[byte]byte{}
	if len(limits) >= first+size*count {
		for i := range count {
			limit[limits[first+i*size]] = limits[first+i*size+1]
		}
	}
	add := func(place **int64, value int64) {
		if *place == nil || value > **place {
			*place = &value
		}
	}
	for i := range count {
		row := values[first+i*size:]
		id, flags, value := row[0], row[1], row[3]
		if id == 0 {
			continue
		}
		raw := int64(binary.LittleEndian.Uint32(row[5:])) // the higher bytes may hold something else
		if lowest := limit[id]; flags&1 != 0 && lowest > 0 && value > 0 && value <= lowest {
			disk.Failing = true
		}
		switch id {
		case 5:
			add(&disk.Moved, raw)
		case 9:
			add(&disk.Hours, raw)
		case 187, 198:
			add(&disk.Errors, raw)
		case 197:
			add(&disk.Pending, raw)
		case 199:
			add(&disk.Cable, raw)
		case 174:
			add(&disk.Unsafe, raw)
		case 190, 194:
			if degrees := int(row[5]); degrees > 0 && degrees < 100 && (disk.Temperature == nil || id == 194) {
				disk.Temperature = &degrees
			}
		case 202, 231, 233: // this percentage of the SSD's life is left
			if wear := 100 - int(value); disk.Kind != "HDD" && wear >= 0 && (disk.Wear == nil || wear > *disk.Wear) {
				disk.Wear = &wear
			}
		case 246: // Micron i Crucial, w sektorach
			written := float64(binary.LittleEndian.Uint64(append(append([]byte{}, row[5:11]...), 0, 0))) * 512 / 1e12
			disk.Written = &written
		}
	}
}
